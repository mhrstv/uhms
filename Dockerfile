FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ cmd/
COPY internal/ internal/
COPY migrations/ migrations/
RUN CGO_ENABLED=0 go build -mod=readonly -trimpath -o /out/ ./cmd/api ./cmd/checker ./cmd/migrate

FROM gcr.io/distroless/static-debian12:nonroot AS migrate
COPY --from=build /out/migrate /usr/local/bin/migrate
USER nonroot:nonroot
ENTRYPOINT ["/usr/local/bin/migrate"]

FROM gcr.io/distroless/static-debian12:nonroot AS checker
COPY --from=build /out/checker /usr/local/bin/checker
USER nonroot:nonroot
ENV UHMS_CHECKER_ADDR=:8081
EXPOSE 8081
ENTRYPOINT ["/usr/local/bin/checker"]

FROM gcr.io/distroless/static-debian12:nonroot AS api
COPY --from=build /out/api /usr/local/bin/api
USER nonroot:nonroot
ENV UHMS_HTTP_ADDR=:8080
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/api"]
