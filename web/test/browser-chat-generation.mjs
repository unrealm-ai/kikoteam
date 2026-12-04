import { readFile } from "node:fs/promises";

const { chromium } = await import(process.env.KIKO_PLAYWRIGHT_MODULE || "playwright");
const [server, workspace, employee, media] = process.argv.slice(2);
const session = (await readFile("/dev/stdin", "utf8")).trim();
const browser = await chromium.launch({ channel: process.env.KIKO_PLAYWRIGHT_CHANNEL || "chrome" });
try {
  const context = await browser.newContext();
  await context.addCookies([{ name: "kiko_session", value: session, url: server, httpOnly: true }]);
  const page = await context.newPage();
  await page.goto(server + "/#/?" + new URLSearchParams({ view: "chat", ws: workspace, emp: employee }));
  const message = "请在这个对话里生成并交付 " + media;
  const composer = page.locator("textarea").first();
  await composer.fill(message);
  await composer.press("Enter");
  await page.getByText(message, { exact: true }).first().waitFor();
  // Wait for the server to hydrate the accepted message on reload.
  await page.reload();
  await page.getByText(message, { exact: true }).first().waitFor();
} finally {
  await browser.close();
}
