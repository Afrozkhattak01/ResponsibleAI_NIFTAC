FROM node:20-slim AS dashboard-build
WORKDIR /app/dashboard
COPY dashboard/package*.json ./
RUN npm ci
COPY dashboard/ ./
RUN npm run build

FROM python:3.13-slim AS backend
WORKDIR /app/backend
COPY backend/requirements.txt ./
RUN pip install --no-cache-dir -r requirements.txt
COPY backend/ ./
COPY --from=dashboard-build /app/dashboard/dist /app/dashboard/dist

# Principle of least privilege (security checklist): the API and dashboard
# static files never need root — only the agent (elevated, on endpoints)
# does. keys/ is created here (not just left for signing.py to mkdir at
# runtime) so its ownership is right on the image layer itself — Docker
# copies that ownership up into the named signing_keys volume on first
# mount, otherwise it would land root-owned and unwritable by app.
RUN mkdir -p keys \
    && groupadd --system app && useradd --system --gid app --no-create-home app \
    && chown -R app:app /app
USER app

EXPOSE 8000
CMD ["uvicorn", "main:app", "--host", "0.0.0.0", "--port", "8000"]
