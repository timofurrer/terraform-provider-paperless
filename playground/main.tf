# Copyright Timo Furrer 2026
# SPDX-License-Identifier: MPL-2.0

terraform {
  required_providers {
    paperless = {
      source = "timofurrer/paperless"
    }
  }
}

# NOTE: set TF_CLI_CONFIG_FILE=$(pwd)/.terraformrc, run `make playground` in the
# repository root, start the test instance (make testenv-up) and
# eval "$(../testenv/token.sh)".

provider "paperless" {
}
