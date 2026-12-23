# Toolbox "base": shell, git and the usual build tools. Every other toolbox builds on it.
FROM debian:trixie-slim
LABEL org.opencontainers.image.source=https://github.com/milhero/private-compute-network

ARG DEBIAN_FRONTEND=noninteractive
RUN apt-get update \
 && apt-get install -y --no-install-recommends \
      bash ca-certificates curl git build-essential python3 pkg-config \
      unzip xz-utils zstd jq procps less tzdata mariadb-client \
      acl age rsync openssh-client gnupg sqlite3 file \
 && rm -rf /var/lib/apt/lists/*

# Jobs run with the agent's numeric uid (named "job" by a passwd file the agent mounts), which does
# not own the image's files. Git must accept the job directory anyway.
RUN git config --system safe.directory '*' \
 && git config --system init.defaultBranch main \
 && git config --system advice.detachedHead false

ENV LANG=C.UTF-8
WORKDIR /work
