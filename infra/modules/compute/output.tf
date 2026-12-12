output "instance_name" {
  description = "Name of the instance"
  value       = google_compute_instance.sevendayspoll.name
}

output "instance_zone" {
  description = "Zone of the instance"
  value       = google_compute_instance.sevendayspoll.zone
}
