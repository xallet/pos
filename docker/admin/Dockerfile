FROM node:20-alpine
WORKDIR /app
COPY backend/admin/package*.json ./
RUN npm install
COPY backend/admin/ ./
ENV PORT=8085
EXPOSE 8085
CMD ["node", "index.js"]
