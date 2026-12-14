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
# core build.rs 只从仓库内候选路径内嵌 pdfium；Chromium 8206 含 pdfium-render 0.9 所需符号
RUN apt-get update \
    && apt-get install -y --no-install-recommends curl ca-certificates \
    && rm -rf /var/lib/apt/lists/* \
    && curl -fsSL "https://github.com/bblanchon/pdfium-binaries/releases/download/chromium%2F8206/pdfium-linux-x64.tgz" \
        | tar -xz -C /tmp \
    && cp /tmp/lib/libpdfium.so /src/Handwriting-sim-rs/libpdfium.so
WORKDIR /src/Handwriting-sim-web/render-worker
RUN cargo build --release --bin import-rasterizer

FROM debian:bookworm-slim
RUN apt-get update \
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
