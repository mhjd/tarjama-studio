import { test, expect } from "@playwright/test";
import type { Project } from "../src/api";
import { mockReviewSubtitles } from "./review-helpers";

for (const viewport of [
  { width: 1440, height: 932 },
  { width: 393, height: 852 },
  { width: 412, height: 915 },
]) {
  test(`player contains injected controls at ${viewport.width}px`, async ({
    browser,
  }) => {
    const context = await browser.newContext({ viewport });
    const page = await context.newPage();
    await page.goto("/");
    await page.getByRole("button", { name: "Compte test alice" }).click();
    await page
      .getByRole("button", { name: /^Ouvrir le projet Cours d’arabe/ })
      .click();
    const player = page.getByRole("region", { name: "Lecteur vidéo" });
    const play = page.getByRole("button", { name: "Lecture", exact: true });
    await expect(play).toBeVisible();
    await expect(page.locator("video")).toHaveJSProperty("playbackRate", 1);
    const before = await play.boundingBox();
    const playerBefore = await player.boundingBox();
    await player.screenshot({
      path: `test-results/player-${viewport.width}-normal.png`,
    });
    // An extension inserts a shadow host next to <video>. Its controls are not app UI.
    await page.locator("video").evaluate((video) => {
      const host = document.createElement("div");
      host.className = "vsc-controller";
      host.attachShadow({ mode: "open" }).innerHTML =
        "<span>2.20 <button>«</button> <button>−</button> <button>+</button> <button>»</button> <button>×</button></span>";
      video.before(host);
    });
    await player.screenshot({
      path: `test-results/player-${viewport.width}-injected.png`,
    });
    const after = await play.boundingBox();
    const playerAfter = await player.boundingBox();
    expect(Math.abs(after!.x - before!.x)).toBeLessThan(1);
    expect(Math.abs(after!.y - before!.y)).toBeLessThan(1);
    expect(Math.abs(playerAfter!.height - playerBefore!.height)).toBeLessThan(
      1,
    );
    await page.getByRole("button", { name: "Agrandir la vidéo" }).click();
    await expect(
      page.getByRole("button", { name: "Réduire la vidéo" }),
    ).toBeVisible();
    const expanded = await player.boundingBox();
    const video = await page.locator("video").boundingBox();
    expect(video!.y + video!.height).toBeLessThanOrEqual(
      (await play.boundingBox())!.y,
    );
    expect(expanded!.x).toBeGreaterThanOrEqual(0);
    expect(expanded!.x + expanded!.width).toBeLessThanOrEqual(viewport.width);
    await player.screenshot({
      path: `test-results/player-${viewport.width}-expanded.png`,
    });
    await context.close();
  });
}

for (const viewport of [
  { width: 393, height: 852 },
  { width: 412, height: 915 },
]) {
  test(`expanded mobile player leaves the active subtitle visible at ${viewport.width}px`, async ({
    page,
  }) => {
    await page.setViewportSize(viewport);
    await page.goto("/");
    await page.getByRole("button", { name: "Compte test alice" }).click();
    let snapshot: Project;
    await mockReviewSubtitles(page, () => snapshot);
    await page.route("**/api/projects/fixture", async (route) => {
      const response = await route.fetch();
      const data = await response.json();
      data.project.stage = "review";
      data.project.translation_source = data.project.arabic_version;
      data.project.segments = Array.from({ length: 30 }, (_, i) => ({
        id: `long-${i}`,
        start_ms: i * 100,
        end_ms: (i + 1) * 100,
        version: 1,
        arabic: "السلام عليكم ورحمة الله",
        french:
          "Voici un sous-titre assez long pour vérifier que toute sa traduction reste visible au-dessus du lecteur agrandi sur téléphone.",
      }));
      snapshot = data.project;
      await route.fulfill({ response, json: data });
    });
    await page.goto("/projets/fixture/traduire");
    await page
      .locator("#segment-long-15")
      .locator("..")
      .getByRole("button", { name: /^00:/ })
      .first()
      .click();
    await page
      .getByRole("button", { name: "Agrandir la vidéo", exact: true })
      .click();
    const player = page.getByRole("region", { name: "Lecteur vidéo" });
    const segment = page.locator("#segment-long-15").locator("..");
    await expect
      .poll(async () => {
        const box = (await segment.boundingBox())!;
        const bar = (await player.boundingBox())!;
        return box.y >= 0 && box.y + box.height <= bar.y;
      })
      .toBe(true);
    expect((await player.boundingBox())!.height).toBeLessThan(
      viewport.height * 0.4,
    );
    await page.screenshot({
      path: `test-results/active-subtitle-expanded-${viewport.width}.png`,
    });
  });
}
