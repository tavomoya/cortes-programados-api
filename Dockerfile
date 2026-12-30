FROM golang:1.27 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /out/api .

FROM python:3.13-slim
COPY requirements.txt /tmp/
RUN pip install --no-cache-dir -r /tmp/requirements.txt && useradd --system app && install -d -o app /data
COPY --from=build /out/api /usr/local/bin/api
USER app
ENV DB_PATH=/data/cortes.db
VOLUME /data
EXPOSE 9000
CMD ["api"]
