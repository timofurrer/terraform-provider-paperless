data "paperless_correspondent" "bank" {
  name = "Bank"
}

# Correspondent names are unique per owner: pick the correspondent of one user
# when several users have one with the same name.
data "paperless_user" "daily" {
  username = "daily-user"
}

data "paperless_correspondent" "daily_bank" {
  name  = "Bank"
  owner = data.paperless_user.daily.id
}

output "bank_correspondent_id" {
  value = data.paperless_correspondent.daily_bank.id
}
