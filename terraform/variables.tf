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

variable "intermediate-ca-key_path" {
  description = "Path to the encrypted intermediate CA private key."
  type        = string
  default     = "../pki/intermediate-ca-key"
  sensitive   = true
}

variable "intermediate-ca-password_path" {
  description = "Path to the intermediate CA private-key password file."
  type        = string
  default     = "../pki/intermediate-ca-password"
  sensitive   = true
}

variable "database_provider" {
  description = "Managed MySQL provider used by step-ca."
  type        = string
  default     = "tidb"

  validation {
    condition     = contains(["tidb", "cloudsql"], var.database_provider)
    error_message = "The database provider must be either tidb or cloudsql."
  }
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

variable "cloudsql_instance_name" {
  description = "Cloud SQL instance name."
  type        = string
  default     = "step-ca-mysql"

  validation {
    condition     = length(var.cloudsql_instance_name) <= 98 && can(regex("^[a-z]([-a-z0-9]*[a-z0-9])?$", var.cloudsql_instance_name))
    error_message = "The Cloud SQL instance name must be at most 98 lowercase letters, digits, or hyphens, and start with a letter."
  }
}

variable "cloudsql_database_name" {
  description = "Cloud SQL MySQL database name created for step-ca."
  type        = string
  default     = "step_ca"

  validation {
    condition     = can(regex("^[A-Za-z0-9_]+$", var.cloudsql_database_name))
    error_message = "The Cloud SQL database name must contain only letters, digits, and underscores."
  }
}

variable "cloudsql_sql_user_name" {
  description = "Cloud SQL MySQL user name used by step-ca."
  type        = string
  default     = "stepca"

  validation {
    condition     = can(regex("^[A-Za-z0-9_]+$", var.cloudsql_sql_user_name))
    error_message = "The Cloud SQL SQL user name must contain only letters, digits, and underscores."
  }
}

variable "cloudsql_tier" {
  description = "Cloud SQL machine type."
  type        = string
  default     = "db-f1-micro"
}

variable "cloudsql_disk_size_gb" {
  description = "Cloud SQL data disk size in GB."
  type        = number
  default     = 10

  validation {
    condition     = var.cloudsql_disk_size_gb >= 10
    error_message = "The Cloud SQL data disk must be at least 10 GB."
  }
}

variable "cloudsql_availability_type" {
  description = "Cloud SQL availability type."
  type        = string
  default     = "ZONAL"

  validation {
    condition     = contains(["ZONAL", "REGIONAL"], var.cloudsql_availability_type)
    error_message = "Cloud SQL availability type must be ZONAL or REGIONAL."
  }
}

variable "cloudsql_backups_enabled" {
  description = "Whether automated Cloud SQL backups are enabled."
  type        = bool
  default     = true
}

variable "cloudsql_deletion_protection" {
  description = "Whether Terraform and the Cloud SQL API protect the instance from deletion."
  type        = bool
  default     = false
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
