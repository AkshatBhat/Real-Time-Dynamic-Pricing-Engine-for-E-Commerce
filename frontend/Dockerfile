#   docker build -t dpe-frontend:local frontend
FROM node:20-alpine AS build
WORKDIR /app
COPY package.json package-lock.json ./
RUN npm ci
COPY . .
# Browser-side WebSocket URL is baked in at build time.
ARG NEXT_PUBLIC_PRICE_WS_URL=ws://localhost:8080/ws/prices
ENV NEXT_PUBLIC_PRICE_WS_URL=${NEXT_PUBLIC_PRICE_WS_URL}
ENV NEXT_TELEMETRY_DISABLED=1
RUN npm run build && npm prune --omit=dev

FROM node:20-alpine
WORKDIR /app
ENV NODE_ENV=production NEXT_TELEMETRY_DISABLED=1
COPY --from=build /app ./
USER node
EXPOSE 3000
CMD ["npm", "start"]
