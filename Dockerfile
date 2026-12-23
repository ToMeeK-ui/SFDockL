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

# --- ffmpeg (Player: Angaben lesen, Ton umwandeln) ---
# Eigener kleiner Build aus der offiziellen Quelle, statisch, LGPL (siehe THIRD_PARTY.md, Version dort mitziehen).
# Läuft auf der Bauarchitektur und übersetzt für das Ziel. Hängt nur an ffmpeg/, nicht an backend/ oder VERSION:
# Ändert sich dort nichts, kommt alles aus dem Cache.
FROM --platform=$BUILDPLATFORM alpine:3.25 AS ffmpeg
ARG BUILDARCH=amd64
ARG TARGETARCH=amd64
RUN apk add --no-cache make nasm
# Zig als C-Compiler mit musl für beide Ziele, aus dem offiziellen PyPI-Paket des Zig-Projekts
RUN set -eu; \
    pypi=https://files.pythonhosted.org/packages; \
    case "$BUILDARCH" in \
      amd64) url=$pypi/59/e3/2a34676370a11c36b7cd04ffb2439c1089c0530cf4b01408c77cf7f8d9c3/ziglang-0.17.1-py3-none-manylinux_2_12_x86_64.manylinux2010_x86_64.musllinux_1_1_x86_64.whl; \
             sum=ea6cc5d87b033cf0aedfbc8f9549a908cae6c50ac31f1698188fa48a74524b54 ;; \
      arm64) url=$pypi/91/72/bb7c4f098ba3e535fa2ebefd9f26327ba63fb0672562959255cb5dd37aff/ziglang-0.17.1-py3-none-manylinux_2_17_aarch64.manylinux2014_aarch64.musllinux_1_1_aarch64.whl; \
             sum=b7c5f02fccd40f89b999ee16a1f5ddced56e6182370f8affe494bcf8a28cf07e ;; \
      *) echo "no compiler for $BUILDARCH"; exit 1 ;; \
    esac; \
    wget -qO /tmp/zig.zip "$url"; \
    echo "$sum  /tmp/zig.zip" | sha256sum -c -; \
    unzip -q /tmp/zig.zip -d /opt; \
    rm /tmp/zig.zip; \
    chmod +x /opt/ziglang/zig
# Signatur geprüft mit dem Schlüssel von ffmpeg.org (FCF9 86EA 15E6 E293 A564 4F10 B432 2F04 D676 58D8)
RUN set -eu; \
    wget -qO /tmp/ffmpeg.tar.xz https://ffmpeg.org/releases/ffmpeg-9.1.tar.xz; \
    echo "1a4d394ae63d190a526cd052eb4415c156b5c5e2df37efab41a7de0b8fde2433  /tmp/ffmpeg.tar.xz" | sha256sum -c -; \
    mkdir /src; \
    tar -xJf /tmp/ffmpeg.tar.xz -C /src --strip-components=1; \
    rm /tmp/ffmpeg.tar.xz
COPY ffmpeg/ /ffmpeg/
WORKDIR /build
RUN ZIG=/opt/ziglang/zig sh /ffmpeg/build.sh /src "$TARGETARCH" /out/bin
RUN mkdir -p /out/licenses && cp /src/COPYING.LGPLv2.1 /src/LICENSE.md /ffmpeg/build.sh /out/licenses/ \
    && cp /opt/ziglang/lib/libc/musl/COPYRIGHT /out/licenses/musl-COPYRIGHT \
    && cp /opt/ziglang/LICENSE /out/licenses/zig-LICENSE
# Selbsttest: geht nur, wenn die Programme auf dem Baurechner laufen (sonst ist das Ziel eine andere Architektur)
RUN if [ "$BUILDARCH" = "$TARGETARCH" ]; then sh /ffmpeg/test.sh /out/bin; else echo "Selbsttest entfällt: $TARGETARCH auf $BUILDARCH"; fi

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
COPY --from=ffmpeg /out/bin/ /usr/local/bin/
COPY --from=ffmpeg /out/licenses/ /usr/share/licenses/ffmpeg/
ENV SFDOCKL_LISTEN=:3001 SFDOCKL_CONFIG=/config
EXPOSE 3001
VOLUME ["/config"]
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 CMD ["/sfdockl", "-health"]
ENTRYPOINT ["/sfdockl"]
