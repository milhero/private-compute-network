# Toolbox "node": base plus Node.js and pnpm.
ARG BASE=pcn-toolbox/base:local
FROM ${BASE}

ARG NODE_MAJOR=22
ARG PNPM_VERSION=9

# The newest release of the major line, checked against the published SHA-256 list.
RUN set -eu; \
    case "$(dpkg --print-architecture)" in \
      amd64) arch=x64 ;; \
      arm64) arch=arm64 ;; \
      *) echo "unsupported architecture" >&2; exit 1 ;; \
    esac; \
    dist="https://nodejs.org/dist/latest-v${NODE_MAJOR}.x"; \
    cd /tmp; \
    curl -fsSLO "$dist/SHASUMS256.txt"; \
    file="$(grep -oE "node-v[0-9.]+-linux-${arch}\.tar\.xz" SHASUMS256.txt | head -n1)"; \
    curl -fsSLO "$dist/$file"; \
    grep " ${file}\$" SHASUMS256.txt | sha256sum -c -; \
    tar -xJf "$file" -C /usr/local --strip-components=1 --no-same-owner \
      --exclude='*/CHANGELOG.md' --exclude='*/README.md' --exclude='*/share/doc'; \
    rm -f SHASUMS256.txt "$file"; \
    npm install -g --no-fund --no-audit "pnpm@${PNPM_VERSION}"; \
    npm cache clean --force; \
    rm -rf /root/.npm; \
    node --version; npm --version; pnpm --version

# Never download a package manager in the middle of a job.
ENV COREPACK_ENABLE_DOWNLOAD_PROMPT=0 \
    COREPACK_ENABLE_AUTO_PIN=0 \
    NPM_CONFIG_UPDATE_NOTIFIER=false \
    NPM_CONFIG_FUND=false
