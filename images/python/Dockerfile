# Toolbox "python": base plus Python 3 with venv and pip, and the headers for packages that build
# native extensions.
ARG BASE=pcn-toolbox/base:local
FROM ${BASE}

ARG DEBIAN_FRONTEND=noninteractive
RUN apt-get update \
 && apt-get install -y --no-install-recommends python3-venv python3-pip python3-dev \
 && rm -rf /var/lib/apt/lists/* \
 && python3 --version

# Jobs create their own virtual environment; pip must not touch the system Python.
ENV PIP_DISABLE_PIP_VERSION_CHECK=1 \
    PYTHONDONTWRITEBYTECODE=1
