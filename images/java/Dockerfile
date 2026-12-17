# Toolbox "java": base plus the JDK 21 and Maven. Gradle projects bring their own wrapper.
ARG BASE=pcn-toolbox/base:local
FROM ${BASE}

ARG DEBIAN_FRONTEND=noninteractive
RUN apt-get update \
 && apt-get install -y --no-install-recommends openjdk-21-jdk-headless maven \
 && rm -rf /var/lib/apt/lists/* \
 && java -version && mvn -version

# Builds run in a fresh container every time; a daemon would only cost memory.
ENV GRADLE_OPTS=-Dorg.gradle.daemon=false \
    MAVEN_ARGS=--batch-mode
