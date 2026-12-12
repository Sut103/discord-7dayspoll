resource "google_iam_workload_identity_pool" "github" {
  project                   = var.project_id
  workload_identity_pool_id = "sevendayspoll-${var.environment}-github"
  display_name              = "sevendayspoll ${var.environment} GitHub"
}

resource "google_iam_workload_identity_pool_provider" "github" {
  project                            = var.project_id
  workload_identity_pool_id          = google_iam_workload_identity_pool.github.workload_identity_pool_id
  workload_identity_pool_provider_id = "github-actions"
  display_name                       = "GitHub Actions"

  attribute_mapping = {
    "google.subject"          = "assertion.sub"
    "attribute.repository_id" = "assertion.repository_id"
    "attribute.ref"           = "assertion.ref"
    "attribute.environment"   = "assertion.environment"
    "attribute.deploy_scope"  = "assertion.repository_id + \"/\" + assertion.environment + \"/\" + assertion.ref"
  }

  # Holding setMetadata on the instance is equivalent to root on it, so only
  # main-branch jobs of the deploy environment in this repository may federate.
  attribute_condition = join(" && ", [
    "assertion.repository_id == \"${var.github_repository_id}\"",
    "assertion.ref == \"refs/heads/main\"",
    "assertion.ref_type == \"branch\"",
    "assertion.environment == \"${var.github_deploy_environment}\"",
    "assertion.event_name in [\"push\", \"workflow_dispatch\"]",
  ])

  oidc {
    issuer_uri = "https://token.actions.githubusercontent.com"
  }
}

resource "google_service_account" "deploy_sa" {
  account_id   = "sevendayspoll-${var.environment}-deploy"
  display_name = "sevendayspoll ${var.environment} Deploy Service Account"
  project      = var.project_id
}

resource "google_service_account_iam_member" "deploy_sa_workload_identity_user" {
  service_account_id = google_service_account.deploy_sa.name
  role               = "roles/iam.workloadIdentityUser"
  member             = "principalSet://iam.googleapis.com/${google_iam_workload_identity_pool.github.name}/attribute.deploy_scope/${var.github_repository_id}/${var.github_deploy_environment}/refs/heads/main"
}

resource "google_project_iam_custom_role" "instance_deployer" {
  project     = var.project_id
  role_id     = "sevendayspoll_${var.environment}_instance_deployer"
  title       = "sevendayspoll ${var.environment} Instance Deployer"
  description = "Update metadata of and restart the sevendayspoll instance"
  permissions = [
    "compute.instances.get",
    "compute.instances.setMetadata",
    "compute.instances.reset",
    "compute.instances.start",
  ]
}

resource "google_compute_instance_iam_member" "deploy_sa_instance_deployer" {
  project       = var.project_id
  zone          = var.instance_zone
  instance_name = var.instance_name
  role          = google_project_iam_custom_role.instance_deployer.name
  member        = "serviceAccount:${google_service_account.deploy_sa.email}"
}

resource "google_service_account_iam_member" "deploy_sa_compute_sa_user" {
  service_account_id = var.compute_service_account_id
  role               = "roles/iam.serviceAccountUser"
  member             = "serviceAccount:${google_service_account.deploy_sa.email}"
}
