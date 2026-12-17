FROM python:3.13-slim@sha256:168d3a5d10f2152f8e8d77b6843ac82c22a846cfefeef7afdf9aa630404e82a7
# Keep affected Debian packages current between pinned base image refreshes.
RUN apt-get update \
    && apt-get install -y --no-install-recommends --only-upgrade \
        libzstd1 libc6 libc-bin libssl3t64 openssl openssl-provider-legacy login.defs passwd \
    && rm -rf /var/lib/apt/lists/*
COPY --chmod=0555 task.py /opt/relayna-cell/task
USER 65532:65532
CMD ["/opt/relayna-cell/task"]
