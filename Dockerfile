FROM golang:1.27.5-trixie@sha256:9e90ede802d84ae4c908cea5ebd9751386bd5c925d94e51c45b38844341e4e50 AS build
WORKDIR /7dayspoll
COPY /app  .
RUN GOARCH=amd64 GOOS=linux go build -tags 7dayspoll-build -o main main.go
FROM gcr.io/distroless/base-debian13:latest@sha256:923cd61432dc06a56a66d41059814c462411d341c2e5aec92f3f281667a6dd69
COPY --from=build /7dayspoll/main /main
ENTRYPOINT [ "/main" ]
