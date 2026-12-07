# The Next.js web app.
#
# Pinned by digest for the reason services/platform/Dockerfile gives: a tag is a
# moving pointer, and an artifact whose inputs can change is not immutable.
#
# Built from the repository root (docker build -f apps/web/Dockerfile .)
# because the app is a pnpm workspace member: the lockfile lives at the root,
# and the generated API contracts it imports live in packages/generated.

FROM node:22.23.5-alpine@sha256:4e5e4d771c83a7427bf92fa7706b43a3bb0e0374ff2583319a4af2e46e05e694 AS build

# pnpm comes from corepack, which reads the version from packageManager in the
# root package.json. The image installs with the same pnpm a contributor does,
# and bumping it is one edit in one place rather than two that can disagree.
# The prompt is off because a build has nobody to answer it.
ENV COREPACK_ENABLE_DOWNLOAD_PROMPT=0 \
    NEXT_TELEMETRY_DISABLED=1
RUN corepack enable

# The repository layout is mirrored rather than flattened, for the reason
# services/intelligence/Dockerfile gives: the app reaches the contracts through
# ../../packages/generated, and that path has to resolve inside the image too.
WORKDIR /repo

# Manifests before source, so a change to the code does not reinstall every
# dependency. --frozen-lockfile refuses to resolve anything the lockfile does
# not already name, so an image cannot quietly acquire a version no contributor
# has. The filter installs the web app alone; the root tooling (spectral,
# openapi-typescript) is for working on the contracts, not for serving pages.
#
# The store is a BuildKit cache mount so tarballs already fetched survive a
# failed or repeated build, and the retries and lowered concurrency are there
# because a registry blip midway through several hundred downloads otherwise
# fails the whole image. Neither changes what is installed: the lockfile still
# pins every version and integrity hash.
COPY package.json pnpm-lock.yaml pnpm-workspace.yaml ./
COPY apps/web/package.json ./apps/web/
RUN --mount=type=cache,id=prepeet-pnpm-store,target=/pnpm-store \
    pnpm install --frozen-lockfile --filter @prepeet/web \
      --store-dir /pnpm-store --network-concurrency 8 \
      --config.fetch-retries=6 --config.fetch-retry-maxtimeout=120000

# Only the TypeScript contracts: the Go and Python halves of packages/generated
# are other services' inputs and would only widen what invalidates this layer.
COPY packages/generated/typescript ./packages/generated/typescript
COPY apps/web ./apps/web
RUN pnpm --filter @prepeet/web build

# The standalone server does not serve .next/static or public by default,
# expecting a CDN in front. Here Caddy proxies everything that is not /api to
# this server, so the server has to have them. They are placed next to
# server.js, where it looks for them.
RUN cp -r apps/web/.next/static apps/web/.next/standalone/apps/web/.next/static \
    && if [ -d apps/web/public ]; then \
         cp -r apps/web/public apps/web/.next/standalone/apps/web/public; \
       fi

FROM node:22.23.5-alpine@sha256:4e5e4d771c83a7427bf92fa7706b43a3bb0e0374ff2583319a4af2e46e05e694

ENV NODE_ENV=production \
    NEXT_TELEMETRY_DISABLED=1 \
    HOSTNAME=0.0.0.0 \
    PORT=3000

# A user with no privileges and no home to write into, as in the intelligence
# image. The base image's own node user is not reused because its uid is shared
# with every other image built on this base, and a distinct uid makes it
# obvious in a process listing which container a process belongs to.
RUN adduser -S -D -H -u 10001 prepeet

# Only the traced output: the server, the files it was shown to load, and the
# static assets copied in above. No pnpm, no dev dependencies, no source.
WORKDIR /app
COPY --from=build /repo/apps/web/.next/standalone ./

USER prepeet
EXPOSE 3000
ENTRYPOINT ["node", "apps/web/server.js"]
