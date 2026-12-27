resource "paperless_custom_field" "customer_number" {
  name      = "Customer number"
  data_type = "string"
}

resource "paperless_custom_field" "period" {
  name      = "Billing period"
  data_type = "string"
}

# Reads the customer number, billing period and date from the bills of one
# company. The positions are pixels of a page image of 1240 x 1754 pixels.
resource "paperless_ocr_template" "energy_bill" {
  name               = "Example Energy bill"
  match              = "Example Energy Ltd"
  matching_algorithm = "exact"
  source_width       = 1240
  source_height      = 1754

  zones = [
    {
      name             = "Number"
      custom_field     = paperless_custom_field.customer_number.id
      x                = 800
      y                = 300
      width            = 300
      height           = 60
      validation_regex = "\\d{8}"
    },
    {
      name         = "Start"
      custom_field = paperless_custom_field.period.id
      x            = 150
      y            = 600
      width        = 250
      height       = 60
    },
    {
      name         = "End"
      custom_field = paperless_custom_field.period.id
      x            = 450
      y            = 600
      width        = 250
      height       = 60
    },
    {
      name        = "Date"
      target      = "created"
      x           = 800
      y           = 200
      width       = 300
      height      = 60
      transform   = "date"
      date_format = "%d.%m.%Y"
    },
  ]

  # Two zones fill the billing period.
  combine_formats = {
    (paperless_custom_field.period.id) = "{Start} to {End}"
  }
}
