# Read-only: one GitHub organisation's teams, by slug — the form Dex sends as "<org>:<team>". Data sources only. The token is GITHUB_TOKEN, from a Secret.
terraform {
  required_providers {
    github = { source = "integrations/github", version = "~> 6.13" }
  }
}

variable "base_url" {
  type    = string
  default = ""
}
variable "org" { type = string }
variable "team_prefix" {
  type    = string
  default = ""
}
variable "max_teams" { type = number }

provider "github" {
  owner    = var.org
  base_url = var.base_url != "" ? var.base_url : null
}

# Takes no organisation argument: it reads the provider's owner.
data "github_organization_teams" "this" {
  summary_only = true
}

locals {
  teams = sort([for t in data.github_organization_teams.this.teams : t.slug if startswith(t.slug, var.team_prefix)])
}

output "team_count" {
  value = length(local.teams)
}

output "teams" {
  value = slice(local.teams, 0, min(var.max_teams, length(local.teams)))
}
