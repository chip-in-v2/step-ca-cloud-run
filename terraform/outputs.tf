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
  value       = tidbcloud_serverless_cluster.step_ca.cluster_id
}

output "tidb_database_name" {
  description = "Database name used by step-ca."
  value       = var.tidb_database_name
}

output "acme_directory_url" {
  description = "ACME directory URL."
  value       = "${google_cloud_run_v2_service.step_ca.uri}/acme/acme/directory"
}
