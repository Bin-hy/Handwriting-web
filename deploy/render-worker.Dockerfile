FROM rust:1.97-bookworm AS build
WORKDIR /src
COPY Handwriting-sim-rs ./Handwriting-sim-rs
COPY Handwriting-sim-web/render-worker ./Handwriting-sim-web/render-worker
WORKDIR /src/Handwriting-sim-web/render-worker
RUN cargo build --release

FROM debian:bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates \
 && rm -rf /var/lib/apt/lists/*
COPY --from=build /src/Handwriting-sim-web/render-worker/target/release/render-worker /usr/local/bin/render-worker
RUN useradd -r -u 10001 worker
USER worker
ENTRYPOINT ["/usr/local/bin/render-worker"]
