resource "google_secret_manager_secret" "intermediate_ca_key" {
  project   = var.google_project_id
  secret_id = "${var.service_name}-intermediate-ca-key"

  replication {
    auto {}
  }

  depends_on = [google_project_service.required]
}

resource "google_secret_manager_secret_version" "intermediate_ca_key" {
  secret      = google_secret_manager_secret.intermediate_ca_key.id
  secret_data = file(var.intermediate_ca_key_path)
}

resource "google_secret_manager_secret" "intermediate_ca_password" {
  project   = var.google_project_id
  secret_id = "${var.service_name}-intermediate-ca-password"

  replication {
    auto {}
  }

  depends_on = [google_project_service.required]
}

resource "google_secret_manager_secret_version" "intermediate_ca_password" {
  secret      = google_secret_manager_secret.intermediate_ca_password.id
  secret_data = file(var.intermediate_ca_password_path)
}

moved {
  from = google_secret_manager_secret.tidb_database_dsn
  to   = google_secret_manager_secret.tidb_database_dsn[0]
}

resource "google_secret_manager_secret" "tidb_database_dsn" {
  count = var.database_provider == "tidb" ? 1 : 0

  project   = var.google_project_id
  secret_id = "${var.service_name}-tidb-database-dsn"

  replication {
    auto {}
  }

  depends_on = [google_project_service.required]
}

moved {
  from = google_secret_manager_secret_version.tidb_database_dsn
  to   = google_secret_manager_secret_version.tidb_database_dsn[0]
}

resource "google_secret_manager_secret_version" "tidb_database_dsn" {
  count = var.database_provider == "tidb" ? 1 : 0

  secret      = google_secret_manager_secret.tidb_database_dsn[0].id
  secret_data = local.tidb_database_dsn
}

resource "google_secret_manager_secret" "cloudsql_database_dsn" {
  count = var.database_provider == "cloudsql" ? 1 : 0

  project   = var.google_project_id
  secret_id = "${var.service_name}-cloudsql-database-dsn"

  replication {
    auto {}
  }

  depends_on = [google_project_service.required]
}

resource "google_secret_manager_secret_version" "cloudsql_database_dsn" {
  count = var.database_provider == "cloudsql" ? 1 : 0

  secret      = google_secret_manager_secret.cloudsql_database_dsn[0].id
  secret_data = local.cloudsql_database_dsn
}

locals {
  database_dsn_secret_id = var.database_provider == "tidb" ? google_secret_manager_secret.tidb_database_dsn[0].secret_id : google_secret_manager_secret.cloudsql_database_dsn[0].secret_id
  database_name          = var.database_provider == "tidb" ? var.tidb_database_name : var.cloudsql_database_name
}

resource "google_secret_manager_secret_iam_member" "runtime_access" {
  for_each = {
    key      = google_secret_manager_secret.intermediate_ca_key.id
    password = google_secret_manager_secret.intermediate_ca_password.id
    database = var.database_provider == "tidb" ? google_secret_manager_secret.tidb_database_dsn[0].id : google_secret_manager_secret.cloudsql_database_dsn[0].id
  }

  project   = var.google_project_id
  secret_id = each.value
  role      = "roles/secretmanager.secretAccessor"
  member    = "serviceAccount:${google_service_account.step_ca.email}"
}
