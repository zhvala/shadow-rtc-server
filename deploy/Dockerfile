FROM alpine:3.19

RUN apk add --no-cache ca-certificates wget

WORKDIR /app

COPY shadow-server ./shadow-server
COPY docker-entrypoint.sh ./entrypoint.sh

RUN chmod +x shadow-server entrypoint.sh

EXPOSE 8802/udp
EXPOSE 8802/tcp

ENTRYPOINT ["./entrypoint.sh"]

# Additional configuration added


# Additional configuration added

# Additional configuration added

