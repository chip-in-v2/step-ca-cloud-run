resource "random_password" "cloudsql_user" {
  count = var.database_provider == "cloudsql" ? 1 : 0

  length  = 36
  special = false

  keepers = {
    instance = var.cloudsql_instance_name
  }
}

resource "google_sql_database_instance" "step_ca" {
  count = var.database_provider == "cloudsql" ? 1 : 0

  project             = var.google_project_id
  name                = var.cloudsql_instance_name
  region              = var.google_region
  database_version    = "MYSQL_8_0"
  deletion_protection = var.cloudsql_deletion_protection

  settings {
    tier              = var.cloudsql_tier
    availability_type = var.cloudsql_availability_type
    disk_type         = "PD_SSD"
    disk_size         = var.cloudsql_disk_size_gb

    backup_configuration {
      enabled = var.cloudsql_backups_enabled
    }

    ip_configuration {
      ipv4_enabled = true
      ssl_mode     = "ENCRYPTED_ONLY"
    }
  }

  depends_on = [google_project_service.cloud_sql]
}

resource "google_sql_database" "step_ca" {
  count = var.database_provider == "cloudsql" ? 1 : 0

  project   = var.google_project_id
  instance  = google_sql_database_instance.step_ca[0].name
  name      = var.cloudsql_database_name
  charset   = "utf8mb4"
  collation = "utf8mb4_unicode_ci"
}

resource "google_sql_user" "step_ca" {
  count = var.database_provider == "cloudsql" ? 1 : 0

  project  = var.google_project_id
  instance = google_sql_database_instance.step_ca[0].name
  name     = var.cloudsql_sql_user_name
  host     = "%"
  password = random_password.cloudsql_user[0].result
}

locals {
  cloudsql_database_dsn = var.database_provider == "cloudsql" ? format(
    "%s:%s@unix(/cloudsql/%s)/?parseTime=true",
    google_sql_user.step_ca[0].name,
    random_password.cloudsql_user[0].result,
    google_sql_database_instance.step_ca[0].connection_name,
  ) : null
}
