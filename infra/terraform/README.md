# infra/terraform

Owner: S4 Platform (Kavan in block 1) · ADR: [0004](../../docs/adr/0004-gke-standard-local-ssd.md)

Creates: VPC + NAT, GKE Standard (general pool + Local SSD pool that scales to 0),
Artifact Registry, GCS buckets (cold tier, payloads), Secret Manager secrets (empty),
Cloud SQL Postgres (private IP), Workload Identity Federation for GitHub Actions, budget alerts.

## First time

```bash
gcloud services enable container.googleapis.com artifactregistry.googleapis.com sqladmin.googleapis.com \
  secretmanager.googleapis.com servicenetworking.googleapis.com iamcredentials.googleapis.com \
  billingbudgets.googleapis.com monitoring.googleapis.com
gcloud storage buckets create gs://<project>-clew-tfstate --location=us-central1 --uniform-bucket-level-access
cp terraform.tfvars.example terraform.tfvars   # fill it in; it's gitignored
terraform init -backend-config="bucket=<project>-clew-tfstate"
terraform plan
terraform apply
```

Then set GitHub repo variables `GCP_PROJECT`, `GCP_WIF_PROVIDER`, `GCP_CI_SERVICE_ACCOUNT` from the outputs,
and set secret values with `gcloud secrets versions add clew-clickhouse-password --data-file=-`.

## Cost

Cluster control plane: free (one zonal cluster). The Local SSD pool costs nothing at 0 nodes.
Cloud SQL `db-custom-1-3840` is the biggest always-on line item. Check the budget dashboard weekly.
