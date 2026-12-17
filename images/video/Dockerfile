# Toolbox "video": browser plus ffmpeg. On a device with an NVIDIA GPU, jobs with resources.gpu
# encode with NVENC; elsewhere with libx264. `pcn-encoder` prints the encoder that works here.
ARG BASE=pcn-toolbox/browser:local
FROM ${BASE}

ARG DEBIAN_FRONTEND=noninteractive
RUN apt-get update \
 && apt-get install -y --no-install-recommends ffmpeg fonts-dejavu-core fonts-noto-core \
 && rm -rf /var/lib/apt/lists/* \
 && ffmpeg -hide_banner -version | head -n1 \
 && if [ "$(dpkg --print-architecture)" = amd64 ]; then ffmpeg -hide_banner -encoders | grep -q h264_nvenc; fi

# The NVIDIA container runtime adds the encoder libraries only when asked for "video".
ENV NVIDIA_DRIVER_CAPABILITIES=compute,utility,video

COPY pcn-encoder /usr/local/bin/pcn-encoder
RUN chmod 0755 /usr/local/bin/pcn-encoder
