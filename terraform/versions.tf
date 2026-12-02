terraform {
  required_version = ">= 1.6"

  required_providers {
    google = {
      source  = "hashicorp/google"
      version = ">= 6.0, < 8.0"
    }
    random = {
      source  = "hashicorp/random"
      version = "~> 3.7"
    }
    tidbcloud = {
      source  = "tidbcloud/tidbcloud"
      version = "~> 0.4.11"
    }
  }
}

provider "google" {
  project = var.google_project_id
  region  = var.google_region
}

provider "tidbcloud" {
  # The provider validates credentials at configuration time even when TiDB resources are disabled.
  public_key  = var.database_provider == "cloudsql" ? "unused" : null
  private_key = var.database_provider == "cloudsql" ? "unused" : null
  sync        = true
}
