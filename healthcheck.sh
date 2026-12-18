#!/bin/sh
# Health check for the AWS Emulator container.
# The emulator creates a new certificate at each start and writes it to
# ${HOME}/.aws/emulator/<port>/ca.pem. This check trusts only that file and
# verifies the certificate of 127.0.0.1. Before the emulator writes ca.pem,
# the check reports unhealthy. It only calls the local health route.
# Set EMULATOR_HEALTHCHECK_PORT when you start the emulator with "-p <port>".
# With the TLS front end, the check also waits until the front end is ready.
set -eu
port="${EMULATOR_HEALTHCHECK_PORT:-9297}"
dir="${HOME}/.aws/emulator/${port}"
if [ -n "${EMULATOR_TLS_NAMES:-}${EMULATOR_TLS_CA_CERT:-}${EMULATOR_HTTP_PORT:-}" ] &&
  [ ! -s "${dir}/tls-ca.pem" ]; then
  echo "unhealthy: the TLS front end is not ready" >&2
  exit 1
fi
if [ ! -s "${dir}/ca.pem" ]; then
  echo "unhealthy: the emulator certificate is not ready" >&2
  exit 1
fi
exec curl -fsS --cacert "${dir}/ca.pem" --max-time 4 "https://127.0.0.1:${port}/__admin/health" -o /dev/null
