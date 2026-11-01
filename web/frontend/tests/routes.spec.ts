import { test, expect, type Page } from "@playwright/test";
async function login(page: Page, path = "/projets/fixture") {
  await page.goto(path);
  await page.getByRole("button", { name: "Compte test alice" }).click();
}
async function edit(page: Page) {
  await expect(
    page.getByRole("heading", {
      name: "Relire arabe et français",
      exact: true,
    }),
  ).toBeVisible();
  await expect(page.locator(".segments")).toHaveAttribute("aria-busy", "false");
  const modify = page
    .getByRole("button", { name: "Modifier les textes", exact: true })
    .first();
  if (await modify.count()) await modify.click();
}
test("legacy deep links reload to the same workspace and support back/forward", async ({
  page,
}) => {
  await login(page, "/projets/fixture/corriger");
  await expect(page).toHaveURL(/\/projets\/fixture$/);
  for (const slug of ["preparer", "corriger", "traduire", "exporter"]) {
    await page.goto(`/projets/fixture/${slug}`);
    await expect(page).toHaveURL(/\/projets\/fixture$/);
    await expect(
      page.getByRole("heading", { name: "Exporter la vidéo", exact: true }),
    ).toBeVisible();
  }
  await page
    .getByRole("button", { name: "← Mes projets", exact: true })
    .click();
  await page
    .getByRole("button", { name: /^Ouvrir le projet Cours d’arabe/ })
    .click();
  await expect(page).toHaveURL(/\/projets\/fixture$/);
  await page.goBack();
  await expect(page).toHaveURL(/\/projets$/);
  await page.goForward();
  await expect(page).toHaveURL(/\/projets\/fixture$/);
  await page.getByRole("button", { name: "Compte", exact: true }).click();
  await page
    .getByRole("button", { name: "Clés API (facultatif)", exact: true })
    .click();
  await page.getByRole("button", { name: "← Retour", exact: true }).click();
  await expect(page).toHaveURL(/\/projets\/fixture$/);
});
test("browser back refuses to lose an unsaved constituent draft", async ({
  page,
}) => {
  await login(page, "/projets");
  await page
    .getByRole("button", { name: /^Ouvrir le projet Cours d’arabe/ })
    .click();
  await edit(page);
  const field = page.getByRole("textbox", { name: "Arabe one", exact: true });
  await page.route("**/segments/one", (route) => route.abort());
  await field.fill("مسودة لا تضيع");
  await page.goBack();
  await expect(page).toHaveURL(/\/projets\/fixture$/);
  await expect(field).toHaveValue("مسودة لا تضيع");
  await expect(page.getByRole("alert").first()).toBeVisible();
});
test("foreign and missing project routes reveal no private project", async ({
  page,
  browser,
}) => {
  const ctx = await browser.newContext();
  const other = await ctx.newPage();
  await other.goto("/projets/fixture/exporter");
  await other.getByRole("button", { name: "Compte test bob" }).click();
  await expect(
    other.getByRole("heading", { name: "Page indisponible" }),
  ).toBeVisible();
  await expect(
    other.getByRole("textbox", { name: "Titre du projet" }),
  ).toHaveCount(0);
  await ctx.close();
  await login(page, "/projets/does-not-exist/corriger");
  await expect(
    page.getByRole("heading", { name: "Page indisponible" }),
  ).toBeVisible();
});
test("browser back saves a title without relying on blur", async ({ page }) => {
  await login(page, "/projets");
  await page
    .getByRole("button", { name: /^Ouvrir le projet Cours d’arabe/ })
    .click();
  const title = page.getByRole("textbox", { name: "Titre du projet" });
  await title.fill("Titre sauvegardé avant navigation");
  await page.goBack();
  await expect(page).toHaveURL(/\/projets$/);
  await page
    .getByRole("button", {
      name: /^Ouvrir le projet Titre sauvegardé avant navigation/,
    })
    .click();
  await title.fill("Cours d’arabe");
  await title.blur();
  await expect
    .poll(
      async () =>
        (await (await page.request.get("/api/projects/fixture")).json()).project
          .title,
    )
    .toBe("Cours d’arabe");
});
