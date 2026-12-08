FROM golang:1.27.4-trixie AS build
WORKDIR /7dayspoll
COPY /app  .
RUN GOARCH=amd64 GOOS=linux go build -tags 7dayspoll-build -o main main.go
FROM gcr.io/distroless/base-debian13:latest
COPY --from=build /7dayspoll/main /main
ENTRYPOINT [ "/main" ]
