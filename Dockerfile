# 第一阶段：编译
FROM ghcr.io/dtapps/golang:1.27.5 AS builder
WORKDIR /app
COPY go.mod ./
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o /release-announce-action .

# 第二阶段：极简运行镜像
FROM ghcr.io/dtapps/alpine:3.25.1
COPY --from=builder /release-announce-action /release-announce-action
ENTRYPOINT ["/release-announce-action"]
