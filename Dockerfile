FROM golang:1.27.4-trixie@sha256:0265811751813d84b20ece57dc7af6c2f9832595c5e8dc3d138f05aca9f9bf28 AS build
WORKDIR /7dayspoll
COPY /app  .
RUN GOARCH=amd64 GOOS=linux go build -tags 7dayspoll-build -o main main.go
FROM gcr.io/distroless/base-debian13:latest@sha256:c2a088eab6618548f6f9077d9db72fe5a8ddc4829e20c7d4a93d1e1bd3105cec
COPY --from=build /7dayspoll/main /main
ENTRYPOINT [ "/main" ]
