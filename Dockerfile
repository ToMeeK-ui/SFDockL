# syntax=docker/dockerfile:1
# SPDX-License-Identifier: MIT

# --- Bauen ---
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
ARG TARGETOS=linux
ARG TARGETARCH=amd64
ARG VERSION=dev
ENV CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH GOFLAGS=-trimpath GOTOOLCHAIN=local
WORKDIR /src
COPY backend/ ./
# Liegt backend/vendor bei (go mod vendor), wird ohne Internet gebaut.
# Sonst werden die Module jetzt geladen.
RUN if [ -d vendor ]; then echo "Module aus vendor/"; else go mod download -x; fi
RUN go build -tags timetzdata -ldflags "-s -w -X main.version=${VERSION}" -o /out/sfdockl ./cmd/sfdockl

# Lizenztexte aller eingebauten Module einsammeln
COPY LICENSE THIRD_PARTY.md /out/licenses/
RUN set -eu; \
    go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}}{{end}}{{end}}' ./cmd/sfdockl | sort -u \
    | xargs go list -m -f '{{.Path}}|{{.Dir}}' \
    | while IFS='|' read -r mod dir; do \
        [ -n "$dir" ] || dir="vendor/$mod"; \
        mkdir -p "/out/licenses/$mod"; \
        find "$dir" -maxdepth 1 -type f \( -iname 'LICEN[CS]E*' -o -iname 'COPYING*' -o -iname 'NOTICE*' \) -exec cp {} "/out/licenses/$mod/" \; ; \
      done

# /bin/sh zeigt auf busybox aus dem Debug-Image, damit sich in Dockhand & Co. eine Shell öffnen lässt.
# Der Link ist hier noch ohne Ziel; COPY nimmt deshalb das ganze Verzeichnis (eine einzelne Datei würde aufgelöst und scheitern).
RUN mkdir -p /out/bin && ln -s /busybox/sh /out/bin/sh

# --- Laufzeit ---
# Debug-Variante von distroless/static: gleiche Basis plus busybox (Shell, ls, id, touch …), läuft weiter ohne root.
FROM gcr.io/distroless/static-debian13:debug-nonroot
# Version wie in der Datei VERSION (0.1.0, 0.1.1 …), Revision = Git-Commit des Quellstands
ARG VERSION=dev
ARG REVISION=""
LABEL org.opencontainers.image.title="SFDockL"       org.opencontainers.image.description="SFDL-Loader für Docker mit Web-Oberfläche"       org.opencontainers.image.version="${VERSION}" org.opencontainers.image.revision="${REVISION}"
COPY --from=build /out/sfdockl /sfdockl
COPY --from=build /out/licenses /usr/share/licenses/sfdockl
COPY --from=build /out/bin/ /bin/
ENV SFDOCKL_LISTEN=:3001 SFDOCKL_CONFIG=/config
EXPOSE 3001
VOLUME ["/config"]
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 CMD ["/sfdockl", "-health"]
ENTRYPOINT ["/sfdockl"]
