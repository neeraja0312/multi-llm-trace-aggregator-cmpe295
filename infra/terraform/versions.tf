terraform {
  required_version = ">= 1.6"
  required_providers {
    google = {
      source  = "hashicorp/google"
      version = "~> 6.0"
    }
  }
  # State lives in GCS. Create the bucket once by hand (see README), then `terraform init`.
  backend "gcs" {
    prefix = "clew/dev"
  }
}

provider "google" {
  project = var.project_id
  region  = var.region
}
