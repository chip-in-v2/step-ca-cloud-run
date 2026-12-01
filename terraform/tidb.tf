resource "tidbcloud_serverless_cluster" "step_ca" {
  project_id   = var.tidb_project_id
  display_name = var.tidb_cluster_display_name

  region = {
    name = var.tidb_region_name
  }

  endpoints = {
    public = {
      disabled = false
    }
  }

  spending_limit = {
    monthly = var.tidb_spending_limit_monthly_cents
  }
}

resource "random_password" "tidb_sql_user" {
  length  = 36
  special = false

  keepers = {
    cluster_id = tidbcloud_serverless_cluster.step_ca.cluster_id
  }
}

resource "tidbcloud_sql_user" "step_ca" {
  cluster_id   = tidbcloud_serverless_cluster.step_ca.cluster_id
  user_name    = "${tidbcloud_serverless_cluster.step_ca.user_prefix}.${var.tidb_sql_user_name}"
  password     = random_password.tidb_sql_user.result
  builtin_role = "role_admin"
}

locals {
  tidb_database_dsn = format(
    "%s:%s@tcp(%s:%d)/?tls=true",
    tidbcloud_sql_user.step_ca.user_name,
    random_password.tidb_sql_user.result,
    tidbcloud_serverless_cluster.step_ca.endpoints.public.host,
    tidbcloud_serverless_cluster.step_ca.endpoints.public.port,
  )
}
