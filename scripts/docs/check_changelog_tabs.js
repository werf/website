// Checks in a browser that the Changelog page opens the tabs selected in the
// URL and keeps the URL in sync with the selected tabs. The page served below
// has the tab markup of _includes/_common/about/changelog.liquid and loads
// tab.css, the jQuery copy, tab.js and changelog.js from assets.
// Run it with `task site:check-changelog-tabs`.
const assert = require("assert");
const fs = require("fs");
const http = require("http");
const path = require("path");
const { chromium } = require("playwright");

const root = path.join(__dirname, "../..");

// Releases and their release channels in the order the template renders them.
const releases = [
  ["2", ["rock-solid", "stable", "ea", "beta", "alpha", "dev"]],
  ["1.2", ["rock-solid", "stable", "ea", "beta", "alpha"]],
];

const active = (isActive) => (isActive ? " active" : "");

const releaseButton = (version, isActive) =>
  `<a href="javascript:void(0)" class="tabs__btn tabs__group__btn${active(isActive)}" data-changelog-version="${version}" onclick="openTab(event, 'tabs__group__btn', 'tabs__group__content', 'group-${version}')">${version}</a>`;

const channelButton = (version, channel, isActive) =>
  `<a href="javascript:void(0)" class="tabs__btn tabs__${version}__channel__btn${active(isActive)}" data-changelog-version="${version}" data-changelog-channel="${channel}" onclick="openTab(event, 'tabs__${version}__channel__btn', 'tabs__${version}__channel__content', 'id-${version}-${channel}')">${channel}</a>`;

const channelContent = (version, channel, isActive) =>
  `<div id="id-${version}-${channel}" class="tabs__content tabs__content_simple tabs__${version}__channel__content${active(isActive)}">${version} ${channel}</div>`;

// As in the template, the first release is open, and within each release the
// first channel other than rock-solid is open.
const releaseContent = (version, channels, isActive) => {
  const openChannel = channels.find((channel) => channel !== "rock-solid");

  return `<div id="group-${version}" class="tabs__content tabs__content_simple tabs__group__content${active(isActive)}">
  <div class="tabs tabs_simple_condensed">
    ${channels.map((channel) => channelButton(version, channel, channel === openChannel)).join("\n    ")}
  </div>
  ${channels.map((channel) => channelContent(version, channel, channel === openChannel)).join("\n  ")}
</div>`;
};

const changelogPage = `<!DOCTYPE html>
<html>
<head>
<link rel="stylesheet" href="/assets/css/tab.css">
<script src="/assets/js/jquery-3.1.0.min.js"></script>
<script>
  // tab.js creates an Asciinema player on every page.
  window.AsciinemaPlayer = { create: () => ({ dispose: () => {} }) };
</script>
<script src="/assets/js/tab.js"></script>
</head>
<body>
<script src="/assets/js/changelog.js"></script>
<div class="tabs tabs_simple_condensed">
  ${releases.map(([version], i) => releaseButton(version, i === 0)).join("\n  ")}
</div>
${releases.map(([version, channels], i) => releaseContent(version, channels, i === 0)).join("\n")}
</body>
</html>
`;

const assets = [
  "/assets/css/tab.css",
  "/assets/js/jquery-3.1.0.min.js",
  "/assets/js/tab.js",
  "/assets/js/changelog.js",
];
const contentTypes = {
  ".css": "text/css",
  ".html": "text/html; charset=utf-8",
  ".js": "text/javascript",
};

const server = http.createServer((req, res) => {
  const { pathname } = new URL(req.url, "http://localhost");

  if (pathname === "/about/changelog.html") {
    res.writeHead(200, { "Content-Type": contentTypes[".html"] });
    res.end(changelogPage);
  } else if (assets.includes(pathname)) {
    res.writeHead(200, {
      "Content-Type": contentTypes[path.extname(pathname)],
    });
    res.end(fs.readFileSync(path.join(root, pathname)));
  } else {
    res.writeHead(404);
    res.end();
  }
});

// The URL query, the highlighted tabs and the tab contents that the user sees.
const getState = (page) =>
  page.evaluate(() => {
    const visible = (selector) =>
      Array.from(document.querySelectorAll(selector)).filter((el) =>
        el.checkVisibility(),
      );

    return {
      search: window.location.search,
      tabs: visible(".tabs__btn.active").map(
        (el) =>
          el.getAttribute("data-changelog-channel") ||
          el.getAttribute("data-changelog-version"),
      ),
      contents: visible(".tabs__content").map((el) => el.id),
    };
  });

const checkState = async (page, step, search, version, channel) => {
  const got = await getState(page);
  const want = {
    search,
    tabs: [version, channel],
    contents: [`group-${version}`, `id-${version}-${channel}`],
  };

  assert.deepStrictEqual(
    got,
    want,
    `${step}: got ${JSON.stringify(got)}, want ${JSON.stringify(want)}`,
  );
};

const releaseSelector = (version) =>
  `[data-changelog-version="${version}"]:not([data-changelog-channel])`;
const channelSelector = (version, channel) =>
  `[data-changelog-version="${version}"][data-changelog-channel="${channel}"]`;

async function main() {
  await new Promise((resolve) => server.listen(0, "127.0.0.1", resolve));
  const pageURL = `http://127.0.0.1:${server.address().port}/about/changelog.html`;

  const browser = await chromium.launch();
  try {
    const page = await browser.newPage();
    const errors = [];
    page.on("pageerror", (error) => errors.push(String(error)));

    await page.goto(pageURL);
    await checkState(page, "open without a query", "", "2", "stable");

    await page.goto(`${pageURL}?channel=ea`);
    await checkState(page, "open ea", "?channel=ea", "2", "ea");

    await page.goto(`${pageURL}?version=1.2&channel=rock-solid`);
    await checkState(
      page,
      "open 1.2 / rock-solid",
      "?version=1.2&channel=rock-solid",
      "1.2",
      "rock-solid",
    );
    const historyLength = await page.evaluate(() => window.history.length);

    await page.click(releaseSelector("2"));
    await checkState(
      page,
      "switch to 2",
      "?version=2&channel=stable",
      "2",
      "stable",
    );

    await page.click(channelSelector("2", "ea"));
    await checkState(
      page,
      "switch to 2 / ea",
      "?version=2&channel=ea",
      "2",
      "ea",
    );

    await page.reload();
    await checkState(page, "reload", "?version=2&channel=ea", "2", "ea");

    assert.strictEqual(
      await page.evaluate(() => window.history.length),
      historyLength,
      "switching tabs added history entries",
    );
    assert.deepStrictEqual(errors, [], "the page has errors");
  } finally {
    await browser.close();
  }
}

main()
  .then(() => console.log("OK: Changelog tabs and the page URL agree"))
  .catch((error) => {
    console.error(error);
    process.exitCode = 1;
  })
  .finally(() => server.close());
