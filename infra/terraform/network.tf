# One VPC, one subnet with secondary ranges for pods and services, and NAT so
# private nodes can pull images. Nodes get no public IPs.

resource "google_compute_network" "clew" {
  name                    = "clew"
  auto_create_subnetworks = false
}

resource "google_compute_subnetwork" "clew" {
  name                     = "clew-${var.region}"
  region                   = var.region
  network                  = google_compute_network.clew.id
  ip_cidr_range            = "10.10.0.0/20"
  private_ip_google_access = true

  secondary_ip_range {
    range_name    = "pods"
    ip_cidr_range = "10.20.0.0/14"
  }
  secondary_ip_range {
    range_name    = "services"
    ip_cidr_range = "10.30.0.0/20"
  }
}

resource "google_compute_router" "clew" {
  name    = "clew"
  region  = var.region
  network = google_compute_network.clew.id
}

resource "google_compute_router_nat" "clew" {
  name                               = "clew"
  router                             = google_compute_router.clew.name
  region                             = var.region
  nat_ip_allocate_option             = "AUTO_ONLY"
  source_subnetwork_ip_ranges_to_nat = "ALL_SUBNETWORKS_ALL_IP_RANGES"
}

# Private services access, so Cloud SQL gets a private IP inside the VPC.
resource "google_compute_global_address" "private_services" {
  name          = "clew-private-services"
  purpose       = "VPC_PEERING"
  address_type  = "INTERNAL"
  prefix_length = 20
  network       = google_compute_network.clew.id
}

resource "google_service_networking_connection" "private_services" {
  network                 = google_compute_network.clew.id
  service                 = "servicenetworking.googleapis.com"
  reserved_peering_ranges = [google_compute_global_address.private_services.name]
}
