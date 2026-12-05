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
  const files = page.getByRole("list", { name: "已发布文件" });
  const preview = files.locator(media === "image" ? "img" : "video");
  await preview.waitFor({ timeout: 85000 });
  await page.reload();
  await preview.waitFor();
  const ready = media === "image" ? el => el.naturalWidth > 0 : el => el.readyState >= 1 && el.duration > 0;
  await page.waitForFunction(ready, await preview.elementHandle());
  const link = files.getByRole("link", {name: "下载"});
  const response = await context.request.get(await link.getAttribute("href").then(href => new URL(href, server).href));
  if (!response.ok() || !(await response.body()).length || !response.headers()["content-disposition"]?.startsWith("attachment")) throw new Error("固定版本下载失败");
  if (media === "video") {
    const piece = await context.request.get(await preview.getAttribute("src").then(src=>new URL(src,server).href), {headers:{Range:"bytes=0-31"}});
    if (piece.status()!==206 || (await piece.body()).length!==32) throw new Error("视频分段读取失败");
    await preview.evaluate(async video=>{ video.muted=true; await video.play(); video.currentTime=video.duration/2; });
    await page.waitForFunction(video=>video.currentTime>0,await preview.elementHandle());
  }
} finally {
  await browser.close();
}
