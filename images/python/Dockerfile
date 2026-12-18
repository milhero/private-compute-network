# Toolbox "python": base plus Python 3 with venv and pip, and the headers for packages that build
# native extensions.
ARG BASE=pcn-toolbox/base:local
FROM ${BASE}

ARG DEBIAN_FRONTEND=noninteractive
RUN apt-get update \
 && apt-get install -y --no-install-recommends python3-venv python3-pip python3-dev \
 && rm -rf /var/lib/apt/lists/* \
 && python3 --version

# uv, for projects whose lock file needs another Python version than Debian's: `uv venv -p 3.12`
# downloads that Python (kept with `cache: [uv]`).
ARG UV_VERSION=0.14.0
RUN python3 -m venv /opt/uv \
 && /opt/uv/bin/pip install --no-cache-dir "uv==${UV_VERSION}" \
 && ln -s /opt/uv/bin/uv /usr/local/bin/uv \
 && uv --version

# Jobs create their own virtual environment; pip must not touch the system Python.
ENV PIP_DISABLE_PIP_VERSION_CHECK=1 \
    PYTHONDONTWRITEBYTECODE=1
