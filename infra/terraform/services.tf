# Artifact Registry, GCS, Secret Manager, Cloud SQL.

resource "google_artifact_registry_repository" "clew" {
  repository_id = "clew"
  location      = var.region
  format        = "DOCKER"

  cleanup_policies {
    id     = "keep-recent"
    action = "KEEP"
    most_recent_versions {
      keep_count = 20
    }
  }
}

# Cold tier for ClickHouse (M5) and large payload offload.
resource "google_storage_bucket" "cold" {
  name                        = "${var.project_id}-clew-cold"
  location                    = var.region
  uniform_bucket_level_access = true
  public_access_prevention    = "enforced"

  lifecycle_rule {
    condition { age = 90 }
    action { type = "Delete" }
  }
}

resource "google_storage_bucket" "payloads" {
  name                        = "${var.project_id}-clew-payloads"
  location                    = var.region
  uniform_bucket_level_access = true
  public_access_prevention    = "enforced"

  lifecycle_rule {
    condition { age = 30 }
    action { type = "Delete" }
  }
}

# Secret containers only. Values are set by hand (`gcloud secrets versions add`),
# never in Terraform, so they never land in state.
resource "google_secret_manager_secret" "secrets" {
  for_each  = toset(["clickhouse-password", "controlplane-db-password", "controlplane-dsn", "controlplane-root-key", "redpanda-sasl-password"])
  secret_id = "clew-${each.value}"
  replication {
    auto {}
  }
}

resource "google_sql_database_instance" "controlplane" {
  name             = "clew-controlplane"
  database_version = "POSTGRES_16"
  region           = var.region
  depends_on       = [google_service_networking_connection.private_services]

  settings {
    tier              = "db-custom-1-3840"
    availability_type = "ZONAL"
    disk_autoresize   = true

    ip_configuration {
      ipv4_enabled    = false
      private_network = google_compute_network.clew.id
    }
    backup_configuration {
      enabled = true
    }
  }

  deletion_protection = true # tenants and keys live here
}

resource "google_sql_database" "controlplane" {
  name     = "controlplane"
  instance = google_sql_database_instance.controlplane.name
}
