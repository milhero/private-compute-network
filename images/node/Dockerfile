# Toolbox "node": base plus Node.js and pnpm 9, 10 and 11; the project picks one (see pnpm).
ARG BASE=pcn-toolbox/base:local
FROM ${BASE}

ARG NODE_MAJOR=22
# The pnpm major versions to install; which one runs is up to the project (see pnpm).
ARG PNPM_MAJORS="9 10 11"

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
    for v in $PNPM_MAJORS; do \
      npm install -g --prefix "/opt/pnpm/$v" --no-fund --no-audit "pnpm@$v"; \
      "/opt/pnpm/$v/bin/pnpm" --version; \
    done; \
    npm cache clean --force; \
    rm -rf /root/.npm; \
    node --version; npm --version

# pnpm and pnpx start the version the project needs: its packageManager field, else pnpm 10.
COPY pnpm /usr/local/bin/pnpm
RUN chmod 0755 /usr/local/bin/pnpm && ln -s pnpm /usr/local/bin/pnpx && \
    cd /tmp && pnpm --version && \
    echo '{"packageManager":"pnpm@9.0.0"}' > package.json && test "$(pnpm --version | cut -d. -f1)" = 9 && \
    rm package.json

# Never download a package manager in the middle of a job: pnpm 10 and 11 would otherwise fetch the
# exact version a project pins (pnpm 10 reads the npm_config_ name, pnpm 11 pmOnFail).
ENV COREPACK_ENABLE_DOWNLOAD_PROMPT=0 \
    COREPACK_ENABLE_AUTO_PIN=0 \
    npm_config_manage_package_manager_versions=false \
    pnpm_config_pm_on_fail=ignore \
    NPM_CONFIG_UPDATE_NOTIFIER=false \
    NPM_CONFIG_FUND=false
