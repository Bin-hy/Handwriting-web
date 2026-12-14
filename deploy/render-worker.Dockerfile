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
WORKDIR /src/Handwriting-sim-web/render-worker
RUN cargo build --release

FROM debian:bookworm-slim
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /src/Handwriting-sim-web/render-worker/target/release/render-worker /usr/local/bin/render-worker
RUN useradd -r -u 10001 worker \
    && mkdir -p /work/jobs \
    && chown -R worker:worker /work
USER worker
ENTRYPOINT ["/usr/local/bin/render-worker"]
