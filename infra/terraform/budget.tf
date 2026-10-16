# Risk 6: credits burn fast. Alerts at 50/75/90% of the monthly budget.

resource "google_monitoring_notification_channel" "budget" {
  for_each     = toset(var.budget_alert_emails)
  display_name = "Clew budget: ${each.value}"
  type         = "email"
  labels = {
    email_address = each.value
  }
}

data "google_project" "this" {}

resource "google_billing_budget" "clew" {
  billing_account = var.billing_account
  display_name    = "clew-monthly"

  budget_filter {
    projects = ["projects/${data.google_project.this.number}"]
  }

  amount {
    specified_amount {
      currency_code = "USD"
      units         = tostring(var.monthly_budget_usd)
    }
  }

  dynamic "threshold_rules" {
    for_each = [0.5, 0.75, 0.9]
    content {
      threshold_percent = threshold_rules.value
    }
  }

  all_updates_rule {
    monitoring_notification_channels = [for c in google_monitoring_notification_channel.budget : c.id]
    disable_default_iam_recipients   = false
  }
}
