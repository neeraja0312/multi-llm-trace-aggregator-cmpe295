# GKE Standard, zonal, with two node pools (ADR 0004).

resource "google_service_account" "nodes" {
  account_id   = "clew-gke-nodes"
  display_name = "Clew GKE nodes"
}

resource "google_project_iam_member" "nodes" {
  for_each = toset([
    "roles/logging.logWriter",
    "roles/monitoring.metricWriter",
    "roles/artifactregistry.reader",
  ])
  project = var.project_id
  role    = each.value
  member  = "serviceAccount:${google_service_account.nodes.email}"
}

resource "google_container_cluster" "clew" {
  name     = "clew-dev"
  location = var.zone

  network    = google_compute_network.clew.id
  subnetwork = google_compute_subnetwork.clew.id

  # We manage node pools ourselves.
  remove_default_node_pool = true
  initial_node_count       = 1

  ip_allocation_policy {
    cluster_secondary_range_name  = "pods"
    services_secondary_range_name = "services"
  }

  private_cluster_config {
    enable_private_nodes    = true
    enable_private_endpoint = false
    master_ipv4_cidr_block  = "172.16.0.0/28"
  }

  workload_identity_config {
    workload_pool = "${var.project_id}.svc.id.goog"
  }

  release_channel {
    channel = "REGULAR"
  }

  deletion_protection = false # dev cluster; we tear down and rebuild on purpose
}

resource "google_container_node_pool" "general" {
  name     = "general"
  cluster  = google_container_cluster.clew.id
  location = var.zone

  autoscaling {
    min_node_count = 1
    max_node_count = 3
  }

  node_config {
    machine_type    = "e2-standard-4"
    disk_size_gb    = 50
    service_account = google_service_account.nodes.email
    oauth_scopes    = ["https://www.googleapis.com/auth/cloud-platform"]
    workload_metadata_config {
      mode = "GKE_METADATA"
    }
  }
}

# Processor state store (Pebble) and ClickHouse. Scales to zero between load tests.
resource "google_container_node_pool" "localssd" {
  name     = "localssd"
  cluster  = google_container_cluster.clew.id
  location = var.zone

  autoscaling {
    min_node_count = 0
    max_node_count = var.localssd_max_nodes
  }

  node_config {
    machine_type    = "n2-standard-8"
    disk_size_gb    = 50
    service_account = google_service_account.nodes.email
    oauth_scopes    = ["https://www.googleapis.com/auth/cloud-platform"]

    # One 375 GB NVMe Local SSD, mounted as ephemeral storage for pods.
    ephemeral_storage_local_ssd_config {
      local_ssd_count = 1
    }

    labels = { "clew/disk" = "localssd" }
    taint {
      key    = "clew/localssd"
      value  = "true"
      effect = "NO_SCHEDULE"
    }
    workload_metadata_config {
      mode = "GKE_METADATA"
    }
  }
}
