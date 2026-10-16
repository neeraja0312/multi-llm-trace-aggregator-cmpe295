output "cluster_name" {
  value = google_container_cluster.clew.name
}

output "registry" {
  value = "${var.region}-docker.pkg.dev/${var.project_id}/${google_artifact_registry_repository.clew.repository_id}"
}

# Put these two in the GitHub repo variables GCP_WIF_PROVIDER and GCP_CI_SERVICE_ACCOUNT.
output "wif_provider" {
  value = google_iam_workload_identity_pool_provider.github.name
}

output "ci_service_account" {
  value = google_service_account.ci.email
}

output "controlplane_db_private_ip" {
  value = google_sql_database_instance.controlplane.private_ip_address
}
