# Console: build with Vite, serve with nginx. /v1 is proxied to the query service.
FROM node:20-alpine AS build
WORKDIR /src
COPY contracts/query/openapi.yaml /contracts/query/openapi.yaml
COPY console/package.json console/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY console/ ./
RUN sed -i 's#\.\./contracts#/contracts#' package.json && npm run build

FROM nginx:1.27-alpine
COPY console/nginx.conf /etc/nginx/conf.d/default.conf
COPY --from=build /src/dist /usr/share/nginx/html
