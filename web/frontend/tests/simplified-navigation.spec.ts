import { keepArabicDrafts, waitForReview } from "./review-helpers";
import { test, expect } from "@playwright/test";

for (const width of [393, 1440]) {
  test(`secondary menus and focused creation at ${width}px`, async ({
    page,
  }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto("/projets");
    await page.getByRole("button", { name: "Compte test alice" }).click();
    await page
      .getByRole("button", { name: "+ Nouvelle vidéo", exact: true })
      .click();
    await expect(
      page.getByRole("heading", { name: "Nouvelle vidéo", exact: true }),
    ).toHaveCount(1);
    await expect(page.getByRole("article")).toHaveCount(0);
    await expect(
      page.getByRole("navigation", { name: "Classement des projets" }),
    ).toHaveCount(0);
    await expect(
      page.getByRole("button", { name: "+ Nouvelle vidéo", exact: true }),
    ).toHaveCount(0);
    await page
      .getByRole("button", { name: "Importer une vidéo", exact: true })
      .click();
    await expect(
      page.getByText(
        "Vidéo conservée 7 jours. Ensuite, réimportez-la pour exporter. Vos textes restent disponibles.",
        { exact: true },
      ),
    ).toBeVisible();
    await expect(page.getByLabel("Vidéo de votre appareil")).toBeEnabled();
    const account = page.getByRole("button", { name: "Compte", exact: true });
    await account.click();
    await expect(account).toHaveAttribute("aria-expanded", "true");
    await page.keyboard.press("Escape");
    await expect(account).toBeFocused();
    await expect(account).toHaveAttribute("aria-expanded", "false");
    await account.click();
    await page.keyboard.press("Tab");
    await expect(
      page.getByRole("button", { name: "Clés API (facultatif)", exact: true }),
    ).toBeFocused();
    await page.keyboard.press("Enter");
    await expect(page).toHaveURL(/\/compte\/cles$/);
    await expect(account).toHaveAttribute("aria-expanded", "false");
    await expect(
      page.getByRole("heading", {
        name: "OpenRouter · correction et traduction",
      }),
    ).toBeVisible();
    await page.getByRole("button", { name: "← Retour", exact: true }).click();
    await expect(page).toHaveURL(/\/projets\/nouveau$/);
    await page
      .getByRole("button", { name: "← Mes projets", exact: true })
      .click();
    const card = page.getByRole("article", {
      name: "Cours d’arabe",
      exact: true,
    });
    const actions = card.getByRole("button", {
      name: "Actions du projet Cours d’arabe",
      exact: true,
    });
    await actions.click();
    await expect(
      card.getByRole("button", { name: "Archiver le projet", exact: true }),
    ).toBeVisible();
    await page
      .getByRole("heading", { name: "Mes projets", exact: true })
      .click();
    await expect(actions).toHaveAttribute("aria-expanded", "false");
    expect(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
    ).toBe(true);
    await page.screenshot({
      path: `test-results/simplified-library-${width}.png`,
      fullPage: true,
    });
  });

  test(`project deletion requires confirmation and preserves drafts on cancel at ${width}px`, async ({
    page,
  }) => {
    await page.setViewportSize({ width, height: 900 });
    await keepArabicDrafts(page);
    await page.goto("/projets/fixture/corriger");
    await page.getByRole("button", { name: "Compte test alice" }).click();
    await waitForReview(page);
    const field = page.getByRole("textbox", { name: "Arabe one", exact: true });
    await field.fill("نص محفوظ قبل إلغاء الحذف");
    let deletes = 0;
    await page.route("**/api/projects/fixture", async (route) => {
      if (route.request().method() === "DELETE") {
        deletes++;
        await route.fulfill({ status: 503, body: "Échec de test" });
      } else await route.fallback();
    });
    const actions = page.getByRole("button", {
      name: "Actions du projet",
      exact: true,
    });
    await actions.click();
    await page
      .getByRole("button", { name: "Supprimer le projet", exact: true })
      .click();
    const dialog = page.getByRole("dialog", {
      name: "Supprimer le projet ?",
      exact: true,
    });
    await expect(dialog).toBeVisible();
    await expect(
      dialog.getByRole("button", { name: "Garder le projet" }),
    ).toBeFocused();
    expect(deletes).toBe(0);
    await page.keyboard.press("Escape");
    await expect(dialog).not.toBeVisible();
    await expect(actions).toBeFocused();
    await expect(field).toHaveValue("نص محفوظ قبل إلغاء الحذف");
    await actions.click();
    await page
      .getByRole("button", { name: "Supprimer le projet", exact: true })
      .click();
    await dialog
      .getByRole("button", { name: "Confirmer la suppression" })
      .click();
    await expect(dialog.getByRole("alert")).toBeVisible();
    expect(deletes).toBe(1);
    await expect(field).toHaveValue("نص محفوظ قبل إلغاء الحذف");
    await dialog.getByRole("button", { name: "Garder le projet" }).click();
    await expect(actions).toBeFocused();
    await page.unrouteAll({ behavior: "wait" });
    await page
      .getByRole("button", { name: "← Mes projets", exact: true })
      .click();
  });
}
