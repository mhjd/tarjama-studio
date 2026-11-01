import { test, expect } from "@playwright/test";
for (const size of [
  { name: "iphone15", width: 393, height: 852 },
  { name: "pixel6", width: 412, height: 915 },
  { name: "macbook15", width: 1440, height: 932 },
]) {
  test(`unified workspace design capture ${size.name}`, async ({
    page,
  }, info) => {
    await page.setViewportSize(size);
    await page.goto("/projets/fixture");
    await page.getByRole("button", { name: "Compte test alice" }).click();
    await expect(
      page.getByRole("heading", { name: "Exporter la vidéo", exact: true }),
    ).toBeVisible();
    await expect(page.locator(".steps")).toHaveCount(0);
    await expect(
      page.getByRole("button", { name: "Modifier les textes" }).first(),
    ).toBeVisible();
    expect(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
    ).toBe(true);
    await page.evaluate(() => window.scrollTo(0, 0));
    await page.screenshot({
      path: info.outputPath(`workspace-${size.name}.png`),
      fullPage: true,
    });
    await page.getByRole("button", { name: "Agrandir la vidéo" }).click();
    await expect(
      page.getByRole("button", { name: "Réduire la vidéo" }),
    ).toHaveAttribute("aria-expanded", "true");
    await page.getByRole("button", { name: "Réduire la vidéo" }).click();
  });
}
