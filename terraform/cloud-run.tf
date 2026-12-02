resource "google_cloud_run_v2_service" "step_ca" {
  name                = var.service_name
  project             = var.google_project_id
  location            = var.google_region
  ingress             = "INGRESS_TRAFFIC_ALL"
  deletion_protection = false

  template {
    annotations = {
      "image-build-id" = terraform_data.container_image.id
    }

    service_account       = google_service_account.step_ca.email
    execution_environment = "EXECUTION_ENVIRONMENT_GEN2"
    timeout               = "300s"

    scaling {
      min_instance_count = var.cloud_run_min_instances
      max_instance_count = var.cloud_run_max_instances
    }

    containers {
      image = local.container_image

      ports {
        name           = "http1"
        container_port = 8080
      }

      resources {
        limits = {
          cpu    = var.cloud_run_cpu
          memory = var.cloud_run_memory
        }
        cpu_idle = true
      }

      env {
        name  = "CERTIFICATE_DNS_SUFFIX"
        value = var.certificate_dns_suffix
      }
      env {
        name  = "DB_NAME"
        value = local.database_name
      }
      env {
        name = "DB_DATA_SOURCE"
        value_source {
          secret_key_ref {
            secret  = local.database_dsn_secret_id
            version = "latest"
          }
        }
      }

      volume_mounts {
        name       = "intermediate-ca-key"
        mount_path = "/run/secrets/step-ca-key"
      }
      volume_mounts {
        name       = "intermediate-ca-password"
        mount_path = "/run/secrets/step-ca-password"
      }
      dynamic "volume_mounts" {
        for_each = var.database_provider == "cloudsql" ? [1] : []
        content {
          name       = "cloudsql"
          mount_path = "/cloudsql"
        }
      }

      startup_probe {
        http_get {
          path = "/health"
          port = 8080
        }
        initial_delay_seconds = 2
        period_seconds        = 5
        failure_threshold     = 30
        timeout_seconds       = 5
      }
    }

    volumes {
      name = "intermediate-ca-key"
      secret {
        secret       = google_secret_manager_secret.intermediate-ca-key.secret_id
        default_mode = 292
        items {
          path    = "value"
          version = "latest"
          mode    = 292
        }
      }
    }
    volumes {
      name = "intermediate-ca-password"
      secret {
        secret       = google_secret_manager_secret.intermediate-ca-password.secret_id
        default_mode = 292
        items {
          path    = "value"
          version = "latest"
          mode    = 292
        }
      }
    }
    dynamic "volumes" {
      for_each = var.database_provider == "cloudsql" ? [1] : []
      content {
        name = "cloudsql"
        cloud_sql_instance {
          instances = [google_sql_database_instance.step_ca[0].connection_name]
        }
      }
    }
  }

  depends_on = [
    terraform_data.container_image,
    google_artifact_registry_repository_iam_member.step_ca_reader,
    google_project_iam_member.step_ca_cloud_sql_client,
    google_secret_manager_secret_iam_member.runtime_access,
    google_secret_manager_secret_version.tidb_database_dsn,
    google_secret_manager_secret_version.cloudsql_database_dsn,
    tidbcloud_sql_user.step_ca,
    google_sql_user.step_ca,
  ]
}

resource "google_cloud_run_v2_service_iam_member" "public" {
  project  = google_cloud_run_v2_service.step_ca.project
  location = google_cloud_run_v2_service.step_ca.location
  name     = google_cloud_run_v2_service.step_ca.name
  role     = "roles/run.invoker"
  member   = "allUsers"
}
