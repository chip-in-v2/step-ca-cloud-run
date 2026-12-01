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

resource "google_secret_manager_secret" "tidb_database_dsn" {
  project   = var.google_project_id
  secret_id = "${var.service_name}-tidb-database-dsn"

  replication {
    auto {}
  }

  depends_on = [google_project_service.required]
}

resource "google_secret_manager_secret_version" "tidb_database_dsn" {
  secret      = google_secret_manager_secret.tidb_database_dsn.id
  secret_data = local.tidb_database_dsn
}

resource "google_secret_manager_secret_iam_member" "runtime_access" {
  for_each = {
    key      = google_secret_manager_secret.intermediate_ca_key.id
    password = google_secret_manager_secret.intermediate_ca_password.id
    database = google_secret_manager_secret.tidb_database_dsn.id
  }

  project   = var.google_project_id
  secret_id = each.value
  role      = "roles/secretmanager.secretAccessor"
  member    = "serviceAccount:${google_service_account.step_ca.email}"
}
