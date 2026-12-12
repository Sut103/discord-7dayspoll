variable "project_id" {
  description = "GCP Project ID"
  type        = string
}

variable "environment" {
  description = "Environment name"
  type        = string
}

variable "github_repository_id" {
  description = "Numeric ID of the GitHub repository allowed to deploy"
  type        = string
}

variable "github_deploy_environment" {
  description = "GitHub Actions environment allowed to deploy"
  type        = string
}

variable "instance_name" {
  description = "Name of the instance to deploy to"
  type        = string
}

variable "instance_zone" {
  description = "Zone of the instance to deploy to"
  type        = string
}

variable "compute_service_account_id" {
  description = "Fully qualified ID of the service account attached to the instance"
  type        = string
}
