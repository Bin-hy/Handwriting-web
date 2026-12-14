FROM rust:1.97-bookworm AS build
ENV CARGO_HOME=/usr/local/cargo
RUN mkdir -p "$CARGO_HOME" && cat > "$CARGO_HOME/config.toml" <<'EOF'
[source.crates-io]
replace-with = "rsproxy-sparse"
[source.rsproxy-sparse]
registry = "sparse+https://rsproxy.cn/index/"
[net]
git-fetch-with-cli = true
EOF
WORKDIR /src
COPY Handwriting-sim-rs ./Handwriting-sim-rs
COPY Handwriting-sim-web/render-worker ./Handwriting-sim-web/render-worker
# core build.rs 只从仓库内候选路径内嵌 pdfium；Chromium 8206 含 pdfium-render 0.9 所需符号。
# GitHub 直连在国内服务器上极慢，优先走代理并校验官方 sha256。
RUN (sed -i 's|deb.debian.org|mirrors.cloud.tencent.com|g' /etc/apt/sources.list.d/debian.sources 2>/dev/null \
        || sed -i 's|deb.debian.org|mirrors.cloud.tencent.com|g' /etc/apt/sources.list) \
    && apt-get update \
    && apt-get install -y --no-install-recommends curl ca-certificates \
    && rm -rf /var/lib/apt/lists/* \
    && (curl -fsSL --retry 2 --max-time 180 \
            "https://ghfast.top/https://github.com/bblanchon/pdfium-binaries/releases/download/chromium%2F8206/pdfium-linux-x64.tgz" \
            -o /tmp/pdfium.tgz \
        || curl -fsSL --retry 2 --max-time 900 \
            "https://github.com/bblanchon/pdfium-binaries/releases/download/chromium%2F8206/pdfium-linux-x64.tgz" \
            -o /tmp/pdfium.tgz) \
    && echo "d9a0530e58ba813240eb699ad47c1c699e4dd6f967941b4a76ca1e9e61f38d89  /tmp/pdfium.tgz" \
        | sha256sum -c - \
    && tar -xzf /tmp/pdfium.tgz -C /tmp \
    && cp /tmp/lib/libpdfium.so /src/Handwriting-sim-rs/libpdfium.so \
    && rm -f /tmp/pdfium.tgz
WORKDIR /src/Handwriting-sim-web/render-worker
RUN cargo build --release --bin import-rasterizer

FROM debian:bookworm-slim
ENV DEBIAN_FRONTEND=noninteractive
RUN (sed -i 's|deb.debian.org|mirrors.cloud.tencent.com|g' /etc/apt/sources.list.d/debian.sources 2>/dev/null \
        || sed -i 's|deb.debian.org|mirrors.cloud.tencent.com|g' /etc/apt/sources.list) \
    && apt-get update \
    && apt-get install -y --no-install-recommends \
        libreoffice-writer \
        fonts-noto-cjk \
        fonts-noto-cjk-extra \
        ca-certificates \
        libgl1 \
        libx11-6 \
        libxcb1 \
        libxext6 \
        libxrender1 \
    && rm -rf /var/lib/apt/lists/* \
    && useradd -r -u 10001 -m -d /home/rasterizer rasterizer \
    && mkdir -p /work/jobs \
    && chown -R rasterizer:rasterizer /work
COPY --from=build /src/Handwriting-sim-web/render-worker/target/release/import-rasterizer /usr/local/bin/import-rasterizer
ENV IMPORT_WORK_DIR=/work \
    HOME=/tmp
WORKDIR /work
USER rasterizer
ENTRYPOINT ["/usr/local/bin/import-rasterizer"]
