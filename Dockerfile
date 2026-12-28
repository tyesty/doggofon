# Doggofon for linux/amd64 and linux/arm64. Debian, because onnxruntime needs glibc.
FROM --platform=$BUILDPLATFORM node:26-bookworm-slim AS ui
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-fund --no-audit
COPY web/ ./
RUN npm run build -- --outDir /ui --emptyOutDir
COPY scripts/licenses.sh /licenses.sh
RUN /licenses.sh npm /licenses

FROM golang:1.27-trixie AS go
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ cmd/
COPY internal/ internal/
COPY --from=ui /ui internal/webui/dist
COPY scripts/licenses.sh /licenses.sh
RUN /licenses.sh go /licenses/go && /licenses.sh go2rtc /licenses/go2rtc
COPY --from=ui /licenses /licenses/web
COPY LICENSE NOTICE /licenses/
# The web page shows them all.
RUN cd /licenses && { cat NOTICE; printf '\n\n=== Doggofon ===\n\n'; cat LICENSE; find go go2rtc web -type f | sort | while read -r f; do printf '\n\n=== %s ===\n\n' "$f"; cat "$f"; done; } > /src/internal/webui/dist/licenses.txt
ARG VERSION=dev
ARG APP_VERSION=
RUN mkdir -p /out && cc -O2 -Wall -Wextra -Werror -o /out/furbo-link internal/furbo/link/link.c
RUN go build -trimpath -ldflags "-s -w -X main.version=$VERSION -X main.appVersion=$APP_VERSION" -o /out/doggofon ./cmd/doggofon

FROM debian:trixie-slim AS parts
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates curl
WORKDIR /src
# FURBO=1 adds ThroughTek's library, which may not be passed on; see NOTICE.
ARG FURBO=0
ARG TARGETARCH
COPY scripts/ scripts/
COPY --from=go /out/furbo-link /tmp/
RUN DOGGOFON_PLATFORM=linux-$TARGETARCH DOGGOFON_FURBO=$FURBO ./scripts/fetch-tools.sh \
 && install -d /opt/doggofon && cp .tools/go2rtc .tools/libonnxruntime.so models/yamnet.onnx models/yolox_tiny.onnx /opt/doggofon/ \
 && if [ "$FURBO" = 1 ]; then cp .tools/libIOTCAPIs_ALL.so /tmp/furbo-link /opt/doggofon/; fi \
 && ./scripts/licenses.sh parts /licenses

FROM debian:trixie-slim
LABEL org.opencontainers.image.source=https://github.com/tyesty/doggofon org.opencontainers.image.licenses=AGPL-3.0-only
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates curl ffmpeg libstdc++6 tzdata \
 && rm -rf /var/lib/apt/lists/* \
 && install -d -o 1000 -g 1000 /data /data/clips
COPY --from=parts /opt/doggofon /opt/doggofon
COPY --from=parts /licenses /usr/share/doc/doggofon
COPY --from=go /licenses /usr/share/doc/doggofon
COPY --from=go /out/doggofon /usr/local/bin/doggofon
USER 1000:1000
ENV DOGGOFON_SERVER=1 DOGGOFON_DATA=/data DOGGOFON_GO2RTC=/opt/doggofon/go2rtc DOGGOFON_ONNXRUNTIME=/opt/doggofon/libonnxruntime.so DOGGOFON_FURBO_LINK=/opt/doggofon/furbo-link DOGGOFON_FURBO_LIBRARY=/opt/doggofon/libIOTCAPIs_ALL.so DOGGOFON_MODEL=/opt/doggofon/yamnet.onnx DOGGOFON_VISION=/opt/doggofon/yolox_tiny.onnx TZ=Europe/Berlin
VOLUME /data
EXPOSE 8470 8557/tcp 8555/udp
HEALTHCHECK --interval=30s --timeout=5s --start-period=20s CMD curl -fs http://127.0.0.1:8470/healthz || exit 1
ENTRYPOINT ["doggofon"]
