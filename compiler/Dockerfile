FROM golang:1.24-alpine AS builder
WORKDIR /src
COPY go.mod ./
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/compiler ./cmd/compiler

FROM debian:bookworm-slim

# Install lean TeX Live with pdflatex, xelatex, common CV packages, and poppler-utils (pdfinfo).
RUN apt-get -o Acquire::Retries=5 -o Acquire::http::Timeout=60 update \
    && apt-get -o Acquire::Retries=5 -o Acquire::http::Timeout=60 install -y --no-install-recommends \
    texlive-latex-base \
    texlive-latex-recommended \
    texlive-latex-extra \
    texlive-lang-french \
    texlive-fonts-recommended \
    texlive-xetex \
    lmodern \
    poppler-utils \
    ca-certificates \
    && rm -rf /var/lib/apt/lists/* \
    && groupadd -g 10002 texuser \
    && useradd -u 10002 -g texuser -M -s /usr/sbin/nologin texuser \
    && mkdir -p /tmp/builds \
    && chown texuser:texuser /tmp/builds

COPY --from=builder /out/compiler /usr/local/bin/compiler

USER texuser
ENV PORT=8090
EXPOSE 8090

ENTRYPOINT ["/usr/local/bin/compiler"]
