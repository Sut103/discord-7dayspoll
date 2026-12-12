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

  validation {
    condition     = can(regex("^[1-9][0-9]*$", var.github_repository_id))
    error_message = "github_repository_id must be the numeric repository ID, not the owner/name."
  }
}

variable "github_deploy_environment" {
  description = "GitHub Actions environment allowed to deploy"
  type        = string

  validation {
    condition     = can(regex("^[A-Za-z0-9._-]{1,64}$", var.github_deploy_environment))
    error_message = "github_deploy_environment must be 1 to 64 characters of letters, digits, '.', '_' or '-'."
  }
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
