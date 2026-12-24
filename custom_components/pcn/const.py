"""Constants of the pcn integration. Plain Python, no Home Assistant imports."""

from __future__ import annotations

from datetime import timedelta

DOMAIN = "pcn"

CONF_URL = "url"
CONF_FINGERPRINT = "fingerprint"
CONF_CODE = "code"
CONF_NAME = "name"
CONF_CERT = "cert_pem"
CONF_KEY = "key_pem"
CONF_CA = "ca_pem"
CONF_ROLES = "roles"

DEFAULT_NAME = "homeassistant"

POLL_INTERVAL = timedelta(seconds=10)
JOB_LIMIT = 50
REQUEST_TIMEOUT = 10.0
# How often to ask whether somebody has typed the number.
JOIN_INTERVAL = 2.0

# Client certificates live 90 days; renew when fewer than 30 remain.
RENEW_BEFORE = timedelta(days=30)
RENEW_RETRY = timedelta(hours=1)

SERVICE_PAUSE_WAKING = "pause_waking"
SERVICE_EXTEND = "extend"

EVENT_JOB_FINISHED = "pcn_job_finished"
EVENT_JOB_FAILED = "pcn_job_failed"
EVENT_SURFACE_CHANGED = "pcn_surface_changed"

ROLE_AGENT = "agent"
ROLE_CLIENT = "client"
ROLE_OBSERVER = "observer"
# Roles that may pause and wake devices.
CONTROL_ROLES = frozenset({ROLE_CLIENT, ROLE_OBSERVER})

PAUSE_OFF = ""
PAUSE_NOW = "now"
PAUSE_AFTER_JOB = "after-job"
