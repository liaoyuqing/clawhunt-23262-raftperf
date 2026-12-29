# Harbor environment image for the raftperf task.
#
# The base image is pinned by digest so the toolchain is reproducible.
# The workspace is vendored, so the build and the benchmark run without
# network access.
FROM golang@sha256:167053a2bb901972bf2c1611f8f52c44d5fe7e762e5cab213708d82c421614db

ENV GOFLAGS=-mod=vendor \
    GOPROXY=off \
    GONOSUMDB=* \
    GONOSUMCHECK=1 \
    GOSUMDB=off \
    GOMAXPROCS=4

WORKDIR /task

COPY environment/workspace /task/environment/workspace
COPY tests /task/tests
COPY solution /task/solution
COPY rubric.md blocking.md instruction.md task.toml /task/

RUN cd /task/environment/workspace \
    && go build ./... \
    && go vet ./store/... ./bench/... \
    && gofmt -l store bench | tee /tmp/gofmt.txt \
    && test ! -s /tmp/gofmt.txt

CMD ["/bin/bash"]
