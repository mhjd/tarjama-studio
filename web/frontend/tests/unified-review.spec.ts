import { test, expect } from "@playwright/test";

test("legacy Arabic project translates on opening and remains one accessible page", async ({
  page,
}) => {
  await page.goto("/projets/fixture/corriger");
  await page.getByRole("button", { name: "Compte test alice" }).click();
  await expect(page).toHaveURL(/\/projets\/fixture$/);
  await expect(
    page.getByRole("list", { name: "Étapes du projet" }),
  ).toHaveCount(0);
  await expect(
    page.getByRole("heading", { name: "Exporter la vidéo", exact: true }),
  ).toBeVisible();
  await expect(
    page.getByRole("heading", {
      name: "Exporter les sous-titres",
      exact: true,
    }),
  ).toBeVisible();
  const subtitles = page.locator(".segments article");
  await expect(subtitles).toHaveCount(1);
  const subtitle = subtitles.first();
  const arabic = subtitle.getByRole("textbox", { name: "Arabe one" });
  const french = subtitle.getByRole("textbox", { name: "Français one" });
  await expect(arabic).not.toHaveValue("");
  await expect(french).not.toHaveValue("");
  await expect(subtitle.getByRole("button")).toHaveCount(1);
  await expect(subtitle.getByRole("button")).toHaveText("00:00 — 00:04");
  await expect(subtitle.getByRole("textbox")).toHaveCount(2);
  await arabic.fill("هذه هي المراجعة العربية.");
  await french.fill("Une seule correction française.");
  await french.blur();
  await expect(page.getByText("Enregistré", { exact: true })).toBeVisible();
  await page.reload();
  await expect(subtitles).toHaveCount(1);
  await expect(arabic).toHaveValue("هذه هي المراجعة العربية.");
  await expect(french).toHaveValue("Une seule correction française.");
  await expect(page).toHaveURL(/\/projets\/fixture$/);
  await expect(
    page.getByRole("button", { name: "Créer la vidéo", exact: true }),
  ).toBeEnabled();
  await expect(
    page.getByRole("checkbox", { name: "Ajouter une version doublée" }),
  ).toBeDisabled();
});

test("three provisional voices are saved privately without enabling generation", async ({
  page,
}) => {
  await page.goto("/compte/voix");
  await page.getByRole("button", { name: "Compte test bob" }).click();
  await expect(page.getByRole("radio")).toHaveCount(3);
  await page.getByRole("radio").nth(1).check();
  await expect(page.getByRole("status")).toHaveText("Enregistré");
  await page.reload();
  await expect(page.getByRole("radio").nth(1)).toBeChecked();
});

test("export waits for the first bilingual review to render", async ({
  page,
}) => {
  await page.goto("/projets");
  await page.getByRole("button", { name: "Compte test alice" }).click();
  let resume!: () => void;
  const hold = new Promise<void>((resolve) => {
    resume = resolve;
  });
  await page.route("**/api/projects/fixture/review-groups", async (route) => {
    await hold;
    await route.continue();
  });
  await page.goto("/projets/fixture");
  await expect(page.getByText("Préparation de la relecture…")).toBeVisible();
  const exportHeading = page.getByRole("heading", {
    name: "Exporter la vidéo",
    exact: true,
  });
  await expect(exportHeading).toHaveCount(0);
  resume();
  await expect(
    page.getByRole("textbox", { name: "Français one" }),
  ).toBeVisible();
  await expect(exportHeading).toBeVisible();
});
