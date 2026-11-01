import { test, expect } from "@playwright/test";
import { mkdir, readFile } from "node:fs/promises";
for (const device of [
  {
    name: "macbook-air15",
    viewport: { width: 1440, height: 932 },
    isMobile: false,
    hasTouch: false,
  },
  {
    name: "pixel6",
    viewport: { width: 412, height: 915 },
    isMobile: true,
    hasTouch: true,
  },
  {
    name: "iphone15",
    viewport: { width: 393, height: 852 },
    isMobile: true,
    hasTouch: true,
  },
]) {
  test(`record unified UI journey ${device.name}`, async ({ browser }) => {
    test.setTimeout(90000);
    const { name, ...options } = device;
    const dir = `test-results/journey-${name}`;
    await mkdir(dir, { recursive: true });
    const ctx = await browser.newContext({
      ...options,
      acceptDownloads: true,
      recordVideo: { dir, size: device.viewport },
    });
    const page = await ctx.newPage();
    const errors: string[] = [];
    page.on("pageerror", (e) => errors.push(e.message));
    async function mark(label: string) {
      await page.waitForTimeout(700);
      expect(
        await page.evaluate(
          () => document.documentElement.scrollWidth <= innerWidth,
        ),
      ).toBe(true);
      await page.screenshot({ path: `${dir}/${label}.png`, fullPage: true });
    }
    try {
      await page.goto("/");
      await page.getByRole("button", { name: "Compte test alice" }).click();
      await page.getByRole("button", { name: "+ Nouvelle vidéo" }).click();
      await page
        .getByRole("button", { name: "Importer une vidéo", exact: true })
        .click();
      await page
        .getByLabel("Titre", { exact: true })
        .fill(`Page unique · ${name}`);
      await page
        .getByLabel("Vidéo de votre appareil")
        .setInputFiles("/tmp/tarjama-storage/fixture.mp4");
      await page
        .getByRole("button", { name: "Commencer", exact: true })
        .click();
      await expect(
        page.getByRole("heading", {
          name: "Relire arabe et français",
          exact: true,
        }),
      ).toBeVisible({ timeout: 30000 });
      await expect(page.locator(".segments")).toHaveAttribute(
        "aria-busy",
        "false",
      );
      await expect(page.locator(".steps")).toHaveCount(0);
      await mark("01-page-unique");
      const mod = page.getByRole("button", {
        name: "Modifier les textes",
        exact: true,
      });
      if (await mod.count()) await mod.first().click();
      const french = page.getByRole("textbox", { name: /^Français / }).first();
      await french.fill("Bienvenue dans cette conférence.");
      await french.blur();
      await expect(page.locator("small[role=status]")).toHaveText("Enregistré");
      await mark("02-retouche");
      const downloadSrt = page.waitForEvent("download");
      await page
        .getByRole("button", {
          name: "Télécharger les sous-titres",
          exact: true,
        })
        .click();
      const srt = await downloadSrt;
      expect(await readFile((await srt.path())!, "utf8")).toContain(
        "Bienvenue dans cette conférence.",
      );
      await page
        .getByRole("combobox", { name: "Qualité", exact: true })
        .selectOption("high");
      await page
        .getByRole("button", { name: "Créer la vidéo", exact: true })
        .click();
      await expect(
        page.getByRole("link", { name: "Télécharger la vidéo", exact: true }),
      ).toBeVisible({ timeout: 30000 });
      await mark("03-export-original");
      const downloadVideo = page.waitForEvent("download");
      await page
        .getByRole("link", { name: "Télécharger la vidéo", exact: true })
        .click();
      const mp4 = await downloadVideo;
      expect((await readFile((await mp4.path())!)).length).toBeGreaterThan(
        1000,
      );
      await expect(
        page.getByRole("checkbox", { name: "Ajouter une version doublée" }),
      ).toBeDisabled();
      expect(errors).toEqual([]);
    } finally {
      await ctx.close();
    }
  });
}
