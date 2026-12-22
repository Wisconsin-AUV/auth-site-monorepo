# The image has the browsers but not the library that drives them. Keep the two
# versions the same.
FROM mcr.microsoft.com/playwright:v1.55.0-noble
WORKDIR /runner
RUN npm install --no-fund --no-audit playwright-core@1.55.0
ENTRYPOINT ["node", "runner.mjs"]
