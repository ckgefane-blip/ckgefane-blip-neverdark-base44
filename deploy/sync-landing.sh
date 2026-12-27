#!/bin/sh
# Copy the one landing page source to the file shipped with the deploy bundle.
#
# The page lives at backend/landing.html and is embedded into the backend
# binary (backend/landing_ui.go). deploy/landing.html is generated from it, so
# the page the backend serves at "/" and the page uploaded to the edge can
# never differ. Run this after any edit to backend/landing.html;
# `go test ./...` fails (TestLandingPageInSync) while the two files differ.
set -eu

root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cp "$root/backend/landing.html" "$root/deploy/landing.html"
echo "synced backend/landing.html -> deploy/landing.html"
