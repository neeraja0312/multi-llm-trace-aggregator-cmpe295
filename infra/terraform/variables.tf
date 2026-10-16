variable "project_id" {
  description = "GCP project id."
  type        = string
}

variable "region" {
  type    = string
  default = "us-central1"
}

variable "zone" {
  description = "Zonal cluster keeps the GKE control plane in the free tier (ADR 0004)."
  type        = string
  default     = "us-central1-a"
}

variable "billing_account" {
  description = "Billing account id, for budget alerts. Format XXXXXX-XXXXXX-XXXXXX."
  type        = string
}

variable "monthly_budget_usd" {
  description = "Alerts fire at 50/75/90% of this."
  type        = number
  default     = 300
}

variable "budget_alert_emails" {
  description = "Who gets budget alerts."
  type        = list(string)
}

variable "github_repo" {
  description = "owner/repo allowed to deploy through Workload Identity Federation."
  type        = string
  default     = "neeraja0312/multi-llm-trace-aggregator-cmpe295"
}

variable "localssd_max_nodes" {
  description = "Upper bound for the Local SSD pool. It scales to 0 when idle."
  type        = number
  default     = 4
}
