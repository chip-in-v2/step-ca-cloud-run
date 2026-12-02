output "cloud_run_url" {
  description = "Public step-ca API URL."
  value       = google_cloud_run_v2_service.step_ca.uri
}

output "container_image" {
  description = "Container image deployed to Cloud Run."
  value       = local.container_image
}

output "tidb_cluster_id" {
  description = "TiDB Cloud serverless cluster ID."
  value       = try(tidbcloud_serverless_cluster.step_ca[0].cluster_id, null)
}

output "database_provider" {
  description = "Managed MySQL provider used by step-ca."
  value       = var.database_provider
}

output "database_name" {
  description = "Database name used by step-ca."
  value       = local.database_name
}

output "tidb_database_name" {
  description = "Configured TiDB Cloud database name (legacy output)."
  value       = var.tidb_database_name
}

output "cloudsql_connection_name" {
  description = "Cloud SQL instance connection name."
  value       = try(google_sql_database_instance.step_ca[0].connection_name, null)
}

output "acme_directory_url" {
  description = "ACME directory URL."
  value       = "${google_cloud_run_v2_service.step_ca.uri}/acme/acme/directory"
}
