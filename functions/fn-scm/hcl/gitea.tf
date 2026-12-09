# Read-only: one Gitea organisation's teams. Data sources only. The token is GITEA_TOKEN, from a Secret.
terraform {
  required_providers {
    gitea = { source = "go-gitea/gitea", version = "~> 0.8" }
  }
}

variable "base_url" { type = string }
variable "org" { type = string }
variable "team_prefix" {
  type    = string
  default = ""
}
variable "max_teams" { type = number }

provider "gitea" {
  base_url = var.base_url
}

# Listing teams needs the token's user to be a member of the organisation.
data "gitea_teams" "this" {
  organisation = var.org
}

locals {
  teams = sort([for t in data.gitea_teams.this.teams : t.name if startswith(t.name, var.team_prefix)])
}

output "team_count" {
  value = length(local.teams)
}

output "teams" {
  value = slice(local.teams, 0, min(var.max_teams, length(local.teams)))
}
