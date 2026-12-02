moved {
  from = tidbcloud_serverless_cluster.step_ca
  to   = tidbcloud_serverless_cluster.step_ca[0]
}

resource "tidbcloud_serverless_cluster" "step_ca" {
  count = var.database_provider == "tidb" ? 1 : 0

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

moved {
  from = random_password.tidb_sql_user
  to   = random_password.tidb_sql_user[0]
}

resource "random_password" "tidb_sql_user" {
  count = var.database_provider == "tidb" ? 1 : 0

  length  = 36
  special = false

  keepers = {
    cluster_id = tidbcloud_serverless_cluster.step_ca[0].cluster_id
  }
}

moved {
  from = tidbcloud_sql_user.step_ca
  to   = tidbcloud_sql_user.step_ca[0]
}

resource "tidbcloud_sql_user" "step_ca" {
  count = var.database_provider == "tidb" ? 1 : 0

  cluster_id   = tidbcloud_serverless_cluster.step_ca[0].cluster_id
  user_name    = "${tidbcloud_serverless_cluster.step_ca[0].user_prefix}.${var.tidb_sql_user_name}"
  password     = random_password.tidb_sql_user[0].result
  builtin_role = "role_admin"
}

locals {
  tidb_database_dsn = var.database_provider == "tidb" ? format(
    "%s:%s@tcp(%s:%d)/?tls=true&parseTime=true",
    tidbcloud_sql_user.step_ca[0].user_name,
    random_password.tidb_sql_user[0].result,
    tidbcloud_serverless_cluster.step_ca[0].endpoints.public.host,
    tidbcloud_serverless_cluster.step_ca[0].endpoints.public.port,
  ) : null
}
