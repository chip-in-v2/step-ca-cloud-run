locals {
  required_services = toset([
    "artifactregistry.googleapis.com",
    "cloudbuild.googleapis.com",
    "run.googleapis.com",
    "secretmanager.googleapis.com",
  ])
}

data "google_project" "current" {
  project_id = var.google_project_id
}

resource "google_project_service" "required" {
  for_each = local.required_services

  project            = var.google_project_id
  service            = each.value
  disable_on_destroy = false
}

resource "google_project_service" "cloud_sql" {
  count = var.database_provider == "cloudsql" ? 1 : 0

  project            = var.google_project_id
  service            = "sqladmin.googleapis.com"
  disable_on_destroy = false
}

resource "google_artifact_registry_repository" "step_ca" {
  project       = var.google_project_id
  location      = var.google_region
  repository_id = var.artifact_repository_id
  description   = "step-ca container images"
  format        = "DOCKER"

  cleanup_policy_dry_run = false
  cleanup_policies {
    id     = "keep-recent"
    action = "KEEP"
    most_recent_versions {
      keep_count = 5
    }
  }

  depends_on = [google_project_service.required]
}

resource "google_service_account" "step_ca" {
  project      = var.google_project_id
  account_id   = "${var.service_name}-runtime"
  display_name = "step-ca Cloud Run runtime"
}

resource "google_artifact_registry_repository_iam_member" "step_ca_reader" {
  project    = google_artifact_registry_repository.step_ca.project
  location   = google_artifact_registry_repository.step_ca.location
  repository = google_artifact_registry_repository.step_ca.name
  role       = "roles/artifactregistry.reader"
  member     = "serviceAccount:${google_service_account.step_ca.email}"
}

resource "google_project_iam_member" "step_ca_cloud_sql_client" {
  count = var.database_provider == "cloudsql" ? 1 : 0

  project = var.google_project_id
  role    = "roles/cloudsql.client"
  member  = "serviceAccount:${google_service_account.step_ca.email}"
}
