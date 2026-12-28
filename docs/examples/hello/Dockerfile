FROM docker.io/library/busybox:1.37.0@sha256:a7dbc319b1438115a207e11930dc4bb3e643dcb3ec0bdd694bb36cd8fad289ec
WORKDIR /www
COPY index.html /www/
ARG RELEASE=v1
RUN case "$RELEASE" in v1|v2) ;; *) echo 'Choose v1 or v2' >&2; exit 2 ;; esac \
    && sed -i "s/__RELEASE__/$RELEASE/g" index.html \
    && printf '%s\n' "$RELEASE" > version.txt \
    && printf 'ok\n' > ready \
    && chmod 0755 /www && chmod 0644 index.html ready version.txt
LABEL org.opencontainers.image.title="Codename Hello" org.opencontainers.image.version="$RELEASE"
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/bin/busybox", "httpd", "-f", "-p", "8080", "-h", "/www"]
