terraform {
  required_version = ">= 1.6, < 2.0"
  required_providers {
    kubernetes = {
      source  = "hashicorp/kubernetes"
      version = "~> 2.38.0"
    }
  }
}

variable "kubeconfig" {
  type    = string
  default = "~/.kube/config"
}
variable "context" {
  type    = string
  default = "kind-pgflight"
}
variable "password" {
  type      = string
  sensitive = true
}
variable "replication_password" {
  type      = string
  sensitive = true
}

provider "kubernetes" {
  config_path    = pathexpand(var.kubeconfig)
  config_context = var.context
}

resource "kubernetes_namespace_v1" "lab" {
  metadata { name = "pgflight" }
}

resource "kubernetes_secret_v1" "postgres" {
  metadata {
    name      = "postgres-credentials"
    namespace = kubernetes_namespace_v1.lab.metadata[0].name
  }
  data = {
    PATRONI_SUPERUSER_PASSWORD   = var.password
    PATRONI_REWIND_PASSWORD      = var.password
    PATRONI_REPLICATION_PASSWORD = var.replication_password
  }
}

resource "kubernetes_config_map_v1" "haproxy" {
  metadata {
    name      = "haproxy"
    namespace = kubernetes_namespace_v1.lab.metadata[0].name
  }
  data = { "haproxy.cfg" = file("${path.module}/../generated/haproxy.cfg") }
}

locals {
  manifests = fileset("${path.module}/../kubernetes", "*.yaml")
}
resource "kubernetes_manifest" "lab" {
  for_each = local.manifests
  manifest = yamldecode(templatefile("${path.module}/../kubernetes/${each.value}", {
    haproxy_hash = sha256(file("${path.module}/../generated/haproxy.cfg"))
  }))
  depends_on = [kubernetes_namespace_v1.lab, kubernetes_secret_v1.postgres, kubernetes_config_map_v1.haproxy]
}

output "connect" {
  value = "kubectl --context kind-pgflight -n pgflight port-forward service/haproxy 55432:5432"
}
