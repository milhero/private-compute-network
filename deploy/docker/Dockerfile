# The hub in a container. make image builds it from dist/.
FROM gcr.io/distroless/static-debian12:nonroot
ARG TARGETARCH
COPY dist/linux-${TARGETARCH}/pcn-hub /usr/local/bin/pcn-hub
COPY --chown=nonroot:nonroot deploy/docker/data /data
ENV PCN_HOME=/data
VOLUME /data
EXPOSE 7443
ENTRYPOINT ["/usr/local/bin/pcn-hub"]
CMD ["serve", "--init"]
