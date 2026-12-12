provider "google" {
  project = var.project_id
  region  = local.region
}

module "api" {
  source = "../../modules/api"

  project_id = var.project_id
}

module "network" {
  source = "../../modules/network"

  project_id  = var.project_id
  environment = var.environment
  region      = local.region

  depends_on = [module.api]
}

module "iam" {
  source = "../../modules/iam"

  project_id  = var.project_id
  environment = var.environment

  depends_on = [module.api]
}

module "secret_manager" {
  source = "../../modules/secret_manager"

  project_id                     = var.project_id
  environment                    = var.environment
  secret_value_discord_bot_token = var.secret_value_discord_bot_token

  depends_on = [module.api]
}

module "compute" {
  source = "../../modules/compute"

  project_id                    = var.project_id
  environment                   = var.environment
  region                        = local.region
  zone                          = local.zone
  machine_type                  = local.machine_type
  docker_image                  = var.docker_image
  service_account_email         = module.iam.compute_service_account_email
  network_name                  = module.network.network_name
  subnet_name                   = module.network.subnet_name
  secret_name_discord_bot_token = module.secret_manager.secret_name_discord_bot_token

  depends_on = [
    module.api,
    module.network,
    module.iam,
    module.secret_manager
  ]
}

module "deploy" {
  source = "../../modules/deploy"

  project_id                 = var.project_id
  environment                = var.environment
  github_repository_id       = var.github_repository_id
  github_deploy_environment  = local.github_deploy_environment
  instance_name              = module.compute.instance_name
  instance_zone              = module.compute.instance_zone
  compute_service_account_id = module.iam.compute_service_account_id

  depends_on = [module.api]
}
