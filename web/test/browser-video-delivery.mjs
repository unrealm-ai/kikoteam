import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { readFile } from "node:fs/promises";

const { chromium } = await import(
  process.env.KIKO_PLAYWRIGHT_MODULE || "playwright"
);
const [server, session, workspace, task, digest] = process.argv.slice(2);
const browser = await chromium.launch({
  channel: process.env.KIKO_PLAYWRIGHT_CHANNEL || "chrome",
});
let page;
try {
  const context = await browser.newContext();
  await context.addCookies([
    { name: "kiko_session", value: session, url: server, httpOnly: true },
  ]);
  page = await context.newPage();
  page.on("response", response => {
    if (response.url().includes("/tasks") && !response.ok())
      console.error("Task API response", response.status(), response.url());
  });
  await page.goto(
    server +
      "/#/?" +
      new URLSearchParams({ view: "tasks", ws: workspace, task }),
  );
  const detail = page.locator('[aria-label="任务详情"]');
  const cardTest = process.env.KIKO_TEST_VIDEO_CARD === "1";
  const delivery = cardTest
    ? detail.locator('[data-task-card] [aria-label="已发布文件"]')
    : detail;
  const video = delivery.locator(cardTest ? "video" : "figure video");
  await video.waitFor({timeout:15000});
  const metadata = await video.evaluate(async (element) => {
    element.muted = true;
    await element.play();
    await new Promise((resolve, reject) => {
      const timer = setTimeout(
        () => reject(new Error("video did not advance")),
        10000,
      );
      const advanced = () => {
        if (element.currentTime < 0.2) return;
        clearTimeout(timer);
        element.removeEventListener("timeupdate", advanced);
        resolve();
      };
      element.addEventListener("timeupdate", advanced);
    });
    element.pause();
    return [
      element.videoWidth,
      element.videoHeight,
      element.duration,
      element.currentTime,
    ];
  });
  assert.deepEqual(metadata.slice(0, 2), [768, 1344]);
  assert.ok(metadata[2] >= 3.5 && metadata[2] <= 5);
  const event = page.waitForEvent("download");
  await delivery.getByRole("link", { name: cardTest ? "下载" : /下载视频/ }).click();
  const download = await event;
  const bytes = await readFile(await download.path());
  assert.equal(createHash("sha256").update(bytes).digest("hex"), digest);
  console.log("Chrome played", metadata, "download SHA-256 matched", digest);
} catch (error) {
  console.error("Chrome visible view:", (await page?.locator("body").innerText()).slice(0,1000));
  throw error;
} finally {
  await browser.close();
}
