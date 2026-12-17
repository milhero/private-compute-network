# Toolbox "browser": node plus a headless Chromium for Playwright, with the system libraries it needs.
ARG BASE=pcn-toolbox/node:local
FROM ${BASE}

# The browser for this Playwright version is part of the image. A project on another version
# installs its own into the playwright cache (cache: [playwright]), once per device.
ARG PLAYWRIGHT_VERSION=1.64.1
ENV PLAYWRIGHT_BROWSERS_PATH=/opt/pcn/playwright
RUN set -eu; \
    npx -y "playwright@${PLAYWRIGHT_VERSION}" install-deps chromium; \
    npx -y "playwright@${PLAYWRIGHT_VERSION}" install chromium; \
    chmod -R a+rX /opt/pcn/playwright; \
    npm cache clean --force; \
    rm -rf /root/.npm /var/lib/apt/lists/*; \
    ls /opt/pcn/playwright
# Jobs run as an unprivileged user without user namespaces. Playwright starts Chromium without its
# own sandbox by default, which works there; the job container is the boundary.
