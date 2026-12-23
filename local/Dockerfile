FROM node:22-bookworm-slim@sha256:bb1bfa8eeb0ecbb463fc52f1b689d147b73f53cc57ab6cf0d22eb27504e27070 AS consumer
# workerd loads system roots at startup even in a loopback-only namespace.
# Use the CA bundle already pinned by the Node image, without fetching packages.
RUN mkdir -p /etc/ssl/certs && node -e "console.log(require('node:tls').rootCertificates.join('\n'))" > /etc/ssl/certs/ca-certificates.crt
ENV SSL_CERT_FILE=/etc/ssl/certs/ca-certificates.crt
WORKDIR /app
COPY package*.json ./
RUN npm ci --ignore-scripts --no-audit --no-fund
COPY store.ts object.mjs consumer-login.mjs decisions.wasm tigerbeetle ./
USER node
COPY authority/ /app/conformance/authority/
COPY login.mjs approval.mjs broker.test.mjs directory.json broker.yaml upstream.yaml /app/local/
RUN node --test local/broker.test.mjs
COPY comparison/ /app/comparison/

FROM consumer AS fixture
COPY demo sandbox ./
