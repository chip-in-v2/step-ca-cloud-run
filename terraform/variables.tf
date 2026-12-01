variable "google_project_id" {
  description = "Google Cloud project ID."
  type        = string
}

variable "google_region" {
  description = "Google Cloud region for Cloud Run and Artifact Registry."
  type        = string
  default     = "us-east1"
}

variable "service_name" {
  description = "Cloud Run service name."
  type        = string
  default     = "step-ca"
}

variable "artifact_repository_id" {
  description = "Artifact Registry repository ID."
  type        = string
  default     = "step-ca"
}

variable "image_tag" {
  description = "Container image tag. Use auto to derive the tag from source hashes."
  type        = string
  default     = "auto"
}

variable "certificate_dns_suffix" {
  description = "DNS suffix allowed by the step-ca authority policy."
  type        = string
}

variable "intermediate_ca_key_path" {
  description = "Path to the encrypted intermediate CA private key."
  type        = string
  default     = "../pki/intermediate_ca_key"
  sensitive   = true
}

variable "intermediate_ca_password_path" {
  description = "Path to the intermediate CA private-key password file."
  type        = string
  default     = "../pki/intermediate_ca_password"
  sensitive   = true
}

variable "tidb_project_id" {
  description = "Optional TiDB Cloud project ID. If null, the provider default project is used."
  type        = string
  default     = null
}

variable "tidb_region_name" {
  description = "TiDB Cloud serverless region resource name."
  type        = string
  default     = "regions/gcp-us-east1"
}

variable "tidb_cluster_display_name" {
  description = "TiDB Cloud serverless cluster display name."
  type        = string
  default     = "step-ca"
}

variable "tidb_database_name" {
  description = "MySQL database name created by step-ca."
  type        = string
  default     = "step_ca"

  validation {
    condition     = can(regex("^[A-Za-z0-9_]+$", var.tidb_database_name))
    error_message = "The TiDB database name must contain only letters, digits, and underscores."
  }
}

variable "tidb_sql_user_name" {
  description = "Suffix of the TiDB SQL user name."
  type        = string
  default     = "stepca"

  validation {
    condition     = can(regex("^[A-Za-z0-9_]+$", var.tidb_sql_user_name))
    error_message = "The TiDB SQL user name must contain only letters, digits, and underscores."
  }
}

variable "tidb_spending_limit_monthly_cents" {
  description = "TiDB Cloud monthly spending limit in US cents."
  type        = number
  default     = 1000

  validation {
    condition     = var.tidb_spending_limit_monthly_cents >= 0
    error_message = "The TiDB Cloud spending limit cannot be negative."
  }
}

variable "cloud_run_min_instances" {
  description = "Minimum Cloud Run instances."
  type        = number
  default     = 1

  validation {
    condition     = var.cloud_run_min_instances >= 0
    error_message = "The Cloud Run minimum instance count cannot be negative."
  }
}

variable "cloud_run_max_instances" {
  description = "Maximum Cloud Run instances."
  type        = number
  default     = 5

  validation {
    condition     = var.cloud_run_max_instances >= 1
    error_message = "The Cloud Run maximum instance count must be at least one."
  }
}

variable "cloud_run_cpu" {
  description = "CPU allocated to the Cloud Run container."
  type        = string
  default     = "1"
}

variable "cloud_run_memory" {
  description = "Memory allocated to the Cloud Run container."
  type        = string
  default     = "512Mi"
}
