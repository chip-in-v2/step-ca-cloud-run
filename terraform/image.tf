locals {
  required_image_files = tolist([
    "${path.module}/../pki/root-ca.crt",
    "${path.module}/../pki/intermediate-ca.crt",
    "${path.module}/../pki/x5c-root-ca.crt",
    "${path.module}/../step-ca/config/jwk-provisioner-public.json",
    "${path.module}/../step-ca/config/jwk-provisioner-encrypted-key.txt",
  ])
  image_artifacts_present = alltrue([
    for path in local.required_image_files : fileexists(path)
  ])
  image_source_hash = sha256(join("", [
    filesha256("${path.module}/../Dockerfile"),
    filesha256("${path.module}/../go.mod"),
    filesha256("${path.module}/../go.sum"),
    filesha256("${path.module}/../cmd/cloud-run-gateway/main.go"),
    filesha256("${path.module}/../internal/stepconfig/config.go"),
    join("", [
      for path in local.required_image_files :
      fileexists(path) ? filesha256(path) : ""
    ]),
  ]))
  image_tag       = var.image_tag == "auto" ? substr(local.image_source_hash, 0, 12) : var.image_tag
  container_image = "${var.google_region}-docker.pkg.dev/${var.google_project_id}/${google_artifact_registry_repository.step_ca.repository_id}/step-ca:${local.image_tag}"
}

resource "terraform_data" "container_image" {
  lifecycle {
    precondition {
      condition     = local.image_artifacts_present
      error_message = "Missing image artifacts. Generate the JWK and place the CA certificates in pki/ as documented in README.md."
    }
  }

  input = {
    image       = local.container_image
    source_hash = local.image_source_hash
  }

  triggers_replace = {
    image       = local.container_image
    source_hash = local.image_source_hash
  }

  provisioner "local-exec" {
    command = "${path.module}/../scripts/build-and-push.sh"
    environment = {
      PROJECT_ID = var.google_project_id
      IMAGE      = local.container_image
    }
  }

  depends_on = [
    google_artifact_registry_repository.step_ca,
    google_project_service.required,
  ]
}
