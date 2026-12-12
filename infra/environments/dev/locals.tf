locals {
  environment  = "dev"
  region       = "us-west1"
  zone         = "us-west1-a"
  machine_type = "e2-micro"

  github_deploy_environment = "gce-dev"
}

variable "project_id" {
  description = "GCP Project ID"
  type        = string
}

variable "environment" {
  description = "Environment name"
  type        = string
}

variable "docker_image" {
  description = "Docker image to run"
  type        = string
}

variable "secret_value_discord_bot_token" {
  description = "Discord bot token"
  type        = string
  sensitive   = true
}

variable "github_repository_id" {
  description = "Numeric ID of the GitHub repository allowed to deploy"
  type        = string

  validation {
    condition     = can(regex("^[1-9][0-9]*$", var.github_repository_id))
    error_message = "github_repository_id must be the numeric repository ID, not the owner/name."
  }
}
