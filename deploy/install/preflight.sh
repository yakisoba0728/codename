#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../.."
python3 -I scripts/lab/live-labs.py --preflight postgres dind k3s
