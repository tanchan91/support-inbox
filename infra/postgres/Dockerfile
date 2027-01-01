# syntax=docker/dockerfile:1

# The same base as plain PostgreSQL, so existing data volumes stay valid. The pgvector image
# is Debian based: another libc sorts text differently, which silently corrupts text indexes.
FROM postgres:18-alpine AS build
RUN apk add --no-cache build-base
ADD --checksum=sha256:4c51677b5620bce4544f06b34e354805ce05662be58927ae6119ce54c4d15952 \
    https://github.com/pgvector/pgvector/archive/refs/tags/v1.0.0.tar.gz /tmp/pgvector.tar.gz
RUN mkdir /src && tar -xzf /tmp/pgvector.tar.gz -C /src --strip-components=1
WORKDIR /src
# Empty OPTFLAGS drops -march=native, so the image also runs on other CPUs than the builder's.
# No LLVM: it is only for JIT and would need a whole compiler toolchain.
RUN make OPTFLAGS="" with_llvm=no && make install OPTFLAGS="" with_llvm=no DESTDIR=/out

FROM postgres:18-alpine
COPY --from=build /out/ /
