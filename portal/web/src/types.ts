// Shapes of the portal API's JSON (see internal/api in the Go server).

export type Service = {
  service_name: string
  author: string
  created_at: string
  deployed_at: string | null
  sync_status: string | null
  health_status: string | null
  revision?: string
  images: string[]
  url: string
  argocd_url: string
  repo_url: string
}

export type PortalEvent = {
  id: number
  service_name: string
  type: 'created' | 'deleted' | 'healthy' | 'deployed' | 'preview_deploy' | 'error'
  actor: string
  message: string
  created_at: string
}

export type Stats = {
  total_services: number
  healthy_services: number
  total_events: number
  time_to_first_deploy_minutes: number | null
  deploys_this_week: number[]
  argocd_available: boolean
}

export type Image = {
  service: string
  tags: string[]
  current_tag: string
  pinned: boolean
  error?: string
}

export type Settings = {
  user: string
  auth_enabled: boolean
  repo: string
  branch: string
  repo_url: string
  argocd_url: string
  image_registry: string
  domain: string
  poll_interval: string
}
