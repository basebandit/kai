FROM --platform=$BUILDPLATFORM golang:1.27.5@sha256:3e9fdd830830e9c6005d172aefd8a14aa1fd193c9975c6cb244b7810173f6d1a AS build

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

# Copy only the source needed to build the binary (no recursive context copy).
COPY *.go ./
COPY cluster/ cluster/
COPY tools/ tools/
COPY cmd/ cmd/

ARG VERSION=dev
ARG COMMIT=none
ARG DATE=unknown
ARG TARGETARCH
RUN CGO_ENABLED=0 GOOS=linux GOARCH=${TARGETARCH} go build \
  -trimpath \
  -ldflags="-s -w -X main.version=${VERSION} -X main.commit=${COMMIT} -X main.date=${DATE}" \
  -o /kai ./cmd/kai

FROM gcr.io/distroless/static:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5

EXPOSE 8080

# Numeric, so that Kubernetes can verify runAsNonRoot.
USER 65532:65532

COPY --from=build /kai /kai

ENTRYPOINT [ "/kai" ]
