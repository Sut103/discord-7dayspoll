output "github_actions_variables" {
  description = "Repository variables to register for the deploy workflow"
  value = {
    GCP_PROJECT_ID                 = var.project_id
    GCP_WORKLOAD_IDENTITY_PROVIDER = module.deploy.workload_identity_provider
    GCP_DEPLOY_SERVICE_ACCOUNT     = module.deploy.deploy_service_account_email
    GCE_INSTANCE_NAME              = module.compute.instance_name
    GCE_INSTANCE_ZONE              = module.compute.instance_zone
  }
}
