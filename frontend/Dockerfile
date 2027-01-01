# syntax=docker/dockerfile:1

FROM node:24-alpine AS build
WORKDIR /app

COPY package.json package-lock.json ./
RUN npm ci

COPY . .
RUN npm run build

FROM nginxinc/nginx-unprivileged:stable-alpine
# Replace the default nginx config; this image runs without root and listens on port 8080.
COPY nginx.conf /etc/nginx/conf.d/default.conf
COPY nginx-upstreams.conf /etc/nginx/conf.d/upstreams.conf
COPY --from=build /app/dist /usr/share/nginx/html
EXPOSE 8080
