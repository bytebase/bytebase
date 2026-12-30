FROM node:26.13.0-slim AS frontend
ARG GIT_COMMIT

RUN npm i -g pnpm@12.29.0

WORKDIR /frontend-build

COPY . .

RUN pnpm --dir ./frontend i
RUN pnpm --dir ./frontend release-docker

FROM golang:1.27.5-alpine3.25 AS backend
ARG VERSION
ARG GIT_COMMIT

ADD go.mod go.sum /

RUN go mod download
RUN apk add --no-cache clang gcc binutils krb5-dev

WORKDIR /backend-build

COPY . .

# Copy frontend asset
COPY --from=frontend /frontend-build/frontend/dist ./backend/server/dist

# -ldflags="-w -s" means omit DWARF symbol table and the symbol table and debug information
RUN CC=clang go build \
  --tags "release,embed_frontend,docker" \
  -ldflags="-extldflags '-Wl,-z,stack-size=0x1000000' -w -s -X 'github.com/bytebase/bytebase/backend/bin/server/cmd.version=${VERSION}' -X 'github.com/bytebase/bytebase/backend/bin/server/cmd.gitcommit=${GIT_COMMIT}'" \
  -o bytebase ./backend/bin/server/main.go

FROM alpine:3.25.1 AS monolithic
ARG VERSION
ARG GIT_COMMIT

# See https://github.com/opencontainers/image-spec/blob/master/annotations.md
LABEL org.opencontainers.image.version=${VERSION}
LABEL org.opencontainers.image.revision=${GIT_COMMIT}

# Create user "bytebase" for running Postgres database and server.
RUN addgroup --gid 113 --system bytebase && adduser --uid 113 --system bytebase && adduser bytebase bytebase
# Directory to store the data, which can be referenced as the mounting point.
RUN mkdir -p /var/opt/bytebase
RUN apk update
RUN apk add --no-cache ca-certificates gnupg curl psmisc procps ncurses krb5
# Install postgresql. Alpine 3.25 dropped postgresql16, so take it from the 3.24 repository.
# Existing embedded data directories are PostgreSQL 16, which newer major versions cannot open.
RUN apk add --repository=https://dl-cdn.alpinelinux.org/alpine/v3.24/community postgresql16
# Generate en_US.UTF-8 locale which is needed to start postgres server.
# Fix the posgres server issue (invalid value for parameter "lc_messages": "en_US.UTF-8").
#RUN echo "en_US.UTF-8 UTF-8" > /etc/locale.gen && locale-gen

# The file indicates running in docker environment.
RUN touch /etc/bb.env
COPY --from=backend /backend-build/bytebase /usr/local/bin/

ENV OPENSSL_CONF=/etc/ssl/
ENV GOGC=50

CMD ["--port", "8080", "--data", "/var/opt/bytebase"]

HEALTHCHECK --interval=5m --timeout=60s CMD curl -f http://localhost:8080/healthz || exit 1

ENTRYPOINT ["bytebase"]
