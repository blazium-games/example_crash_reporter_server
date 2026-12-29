# syntax=docker/dockerfile:1
FROM debian:bookworm-slim AS stackwalk
RUN apt-get update && apt-get install -y --no-install-recommends \
    g++ cmake make python3 ca-certificates \
    && rm -rf /var/lib/apt/lists/*
WORKDIR /src
COPY CMakeLists.txt ./
COPY cmd/minidump_reader ./cmd/minidump_reader
COPY thirdparty/breakpad ./thirdparty/breakpad
RUN cmake -S . -B build -DCMAKE_BUILD_TYPE=Release \
    && cmake --build build --target minidump_reader -j"$(nproc)"

FROM golang:1.26.12-bookworm AS server
WORKDIR /src
COPY go.mod ./
COPY main.go ./
COPY internal ./internal
RUN CGO_ENABLED=0 go build -o /server .

FROM debian:bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends \
    ca-certificates wget \
    && rm -rf /var/lib/apt/lists/*
COPY --from=stackwalk /src/build/minidump_reader /minidump_reader
COPY --from=server /server /server
COPY testdata/symbols /symbols
EXPOSE 8090
HEALTHCHECK --interval=10s --timeout=3s --retries=5 CMD wget -qO- http://127.0.0.1:8090/health || exit 1
ENTRYPOINT ["/server"]
CMD ["-addr", "0.0.0.0:8090", "-data", "/data", "-stackwalk-bin", "/minidump_reader", "-symbols", "/symbols"]
