# Share every new document with a group.
resource "paperless_workflow" "share_new_documents" {
  name = "Share new documents with the family"

  trigger {
    type = "document_added"
  }

  action {
    type                 = "assignment"
    assign_change_groups = [paperless_group.family.id]
  }
}

# Let the configured AI service fill in the metadata of new documents
# (needs AI features enabled on the server).
resource "paperless_workflow" "ai_suggestions" {
  name  = "Apply AI suggestions to new documents"
  order = 10

  trigger {
    type = "document_added"
  }

  action {
    type                 = "apply_ai_suggestions"
    ai_suggestion_fields = ["title", "tags", "correspondent", "document_type"]
    ai_create_missing    = false
  }
}

# Tag scanned invoices from the consumption directory, then notify a webhook.
resource "paperless_workflow" "scanned_invoices" {
  name = "Scanned invoices"

  trigger {
    type            = "consumption_started"
    sources         = ["consume_folder"]
    filter_path     = "*/scans/invoices/*"
    filter_filename = "*.pdf"
  }

  action {
    type                 = "assignment"
    assign_title         = "Invoice {{ added_year }}-{{ added_month }} {{ original_filename }}"
    assign_tags          = [paperless_tag.invoice.id, paperless_tag.inbox.id]
    assign_document_type = 3 # ID of the document type "Invoice"
  }

  action {
    type = "webhook"
    webhook {
      url    = "https://hooks.example.com/paperless"
      params = { title = "{{ doc_title }}" }
    }
  }
}

# Remind about documents whose "Due date" custom field is a week away.
data "paperless_custom_field" "due_date" {
  name = "Due date"
}

resource "paperless_workflow" "due_soon" {
  name = "Due in a week"

  trigger {
    type                       = "scheduled"
    schedule_date_field        = "custom_field"
    schedule_date_custom_field = data.paperless_custom_field.due_date.id
    schedule_offset_days       = -7
    filter_has_tags            = [paperless_tag.invoice.id]
  }

  action {
    type = "email"
    email {
      subject = "Due in a week: {{ doc_title }}"
      body    = "{{ doc_url }}"
      to      = "family@example.com"
    }
  }
}
