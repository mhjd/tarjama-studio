import { test, expect, type Page } from "@playwright/test";
import type { Job, Project } from "../src/api";
import { mockReviewSubtitles } from "./review-helpers";

// Deliberately hold the provider response: the ordinary fixture translates too
// quickly to exercise navigation, failures and cancellation during this window.
async function workflow(page: Page, initialStage = "arabic") {
  const project: Project = {
    id: "fixture",
    title: "Parcours de validation",
    stage: initialStage,
    version: 1,
    arabic_version: 1,
    translation_source: 0,
    duration_ms: 4000,
    media: "fixture.mp4",
    segments: Array.from({ length: 18 }, (_, i) => ({
      id: `flow-${i}`,
      start_ms: i * 200,
      end_ms: (i + 1) * 200,
      arabic: "السلام عليكم ورحمة الله",
      french: "",
      version: 1,
    })),
  };
  const job: Job = {
    id: "translate-held",
    kind: "translate",
    state: "queued",
    progress: 0,
    message: "Traduction en attente…",
    next_attempt_at: "",
    source_version: 1,
  };
  const writes: string[] = [];
  let rejectSave = false;
  await page.route("**/api/projects/fixture", (route) =>
    route.fulfill({
      json: { project, jobs: project.stage === "translating" ? [job] : [] },
    }),
  );
  await mockReviewSubtitles(page, () => project);
  await page.route(
    /\/api\/projects\/fixture\/(segments|review-groups)\/[^/]+$/,
    async (route) => {
      if (rejectSave) return route.abort();
      const body = route.request().postDataJSON();
      const segment = project.segments.find((s) =>
        route.request().url().endsWith(`/${s.id}`),
      )!;
      if ((body.versions?.[0] ?? body.version) !== segment.version)
        return route.fulfill({ status: 409, body: "Version obsolète" });
      writes.push(`save:${body.field}`);
      if (body.field === "arabic") {
        segment.arabic = body.text;
        project.arabic_version++;
        project.stage = project.translation_source > 0 ? "review" : "arabic";
      } else {
        segment.french = body.text;
        if (project.stage === "ready") project.stage = "review";
      }
      if (route.request().url().includes("/review-groups/"))
        segment.review_boundary = true;
      segment.version++;
      project.version++;
      await route.fulfill({ json: project });
    },
  );
  await page.route("**/api/projects/fixture/prepare-review", async (route) => {
    writes.push("prepare-review");
    project.stage = "translating";
    await route.fulfill({ json: project });
  });
  await page.route("**/api/projects/fixture/advance", async (route) => {
    const body = route.request().postDataJSON();
    expect(body.version).toBe(project.version);
    expect(body.stage).toBe(project.stage);
    writes.push(`advance:${body.stage}`);
    project.stage = body.stage === "arabic" ? "translating" : "ready";
    await route.fulfill({ json: project });
  });
  await page.route("**/api/projects/fixture/jobs/*/*", async (route) => {
    job.state = route.request().url().endsWith("/cancel")
      ? "cancelled"
      : "queued";
    job.message =
      job.state === "cancelled"
        ? "Traitement annulé"
        : "Traduction en attente…";
    await route.fulfill({ status: 204 });
  });
  await page.goto(
    `/projets/fixture/${initialStage === "translating" ? "traduire" : "corriger"}`,
  );
  await page.getByRole("button", { name: "Compte test alice" }).click();
  return {
    project,
    job,
    writes,
    rejectSave: () => {
      rejectSave = true;
    },
    finish: () => {
      project.stage = "review";
      project.translation_source = project.arabic_version;
      project.segments.forEach((s) => {
        s.french = "Bonjour à toutes et à tous.";
      });
    },
  };
}

const arabic = (page: Page) => page.getByRole("textbox", { name: /^Arabe / });
const french = (page: Page) =>
  page.getByRole("textbox", { name: /^Français / });
for (const viewport of [
  { width: 393, height: 852 },
  { width: 412, height: 915 },
  { width: 1440, height: 932 },
]) {
  test(`one page keeps corrected Arabic readable and exports blocked during translation at ${viewport.width}px`, async ({
    page,
  }) => {
    await page.setViewportSize(viewport);
    const state = await workflow(page, "translating");
    await expect(page).toHaveURL(/\/projets\/fixture$/);
    await expect(page.locator(".steps")).toHaveCount(0);
    await expect(page.locator(".readonly-arabic")).toHaveCount(18);
    await expect(arabic(page)).toHaveCount(0);
    await expect(french(page)).toHaveCount(0);
    await expect(
      page.getByRole("button", { name: "Créer la vidéo", exact: true }),
    ).toHaveCount(0);
    state.finish();
    await expect(french(page)).toHaveCount(18);
    await expect(
      page.getByRole("button", { name: "Créer la vidéo", exact: true }),
    ).toBeEnabled();
  });
}
test("waiting, failure, cancellation and retry never unlock partial French", async ({
  page,
}) => {
  const state = await workflow(page, "translating");
  for (const status of ["running", "waiting_provider", "failed"]) {
    state.job.state = status;
    state.job.message = `État de test : ${status}`;
    await expect(page.locator(".job")).toContainText(state.job.message);
    await expect(french(page)).toHaveCount(0);
    await expect(arabic(page)).toHaveCount(0);
  }
  await page.getByRole("button", { name: "Réessayer", exact: true }).click();
  await page.getByRole("button", { name: "Annuler", exact: true }).click();
  await expect(
    page.getByText("Traitement annulé.", { exact: false }),
  ).toBeVisible();
  await expect(french(page)).toHaveCount(0);
  await page.getByRole("button", { name: "Reprendre", exact: true }).click();
  state.finish();
  await expect(french(page)).toHaveCount(18);
});
test("leaving the page flushes edits and a failed save retains the draft", async ({
  page,
}) => {
  const state = await workflow(page, "translating");
  state.finish();
  await french(page).first().fill("Une retouche conservée.");
  await page
    .getByRole("button", { name: "← Mes projets", exact: true })
    .click();
  await expect(page).toHaveURL(/\/projets$/);
  expect(state.writes).toEqual(["save:french"]);
  await page.goBack();
  await expect(french(page).first()).toHaveValue("Une retouche conservée.");
  state.rejectSave();
  await french(page).first().fill("Derniers caractères à préserver.");
  await page
    .getByRole("button", { name: "← Mes projets", exact: true })
    .click();
  await expect(page).toHaveURL(/\/projets\/fixture$/);
  await expect(french(page).first()).toHaveValue(
    "Derniers caractères à préserver.",
  );
  await expect(page.getByRole("alert").first()).toBeVisible();
});
test("legacy future URLs never reveal raw transcripts or unlock export", async ({
  page,
}) => {
  const state = await workflow(page, "cleaning");
  for (const stage of [
    "upload",
    "preparing",
    "transcribing",
    "cleaning",
    "translating",
  ]) {
    state.project.stage = stage;
    for (const slug of ["corriger", "traduire", "exporter"]) {
      await page.goto(`/projets/fixture/${slug}`);
      await expect(page).toHaveURL(/\/projets\/fixture$/);
      await expect(arabic(page)).toHaveCount(0);
      await expect(french(page)).toHaveCount(0);
      await expect(
        page.getByRole("button", { name: "Créer la vidéo", exact: true }),
      ).toHaveCount(0);
    }
  }
  expect(state.writes).toEqual([]);
});

test("starting export keeps the reader at the bottom of the same page", async ({
  page,
}) => {
  const state = await workflow(page, "translating");
  state.finish();
  await expect(french(page)).toHaveCount(18);
  await page.route("**/api/projects/fixture/exports", (route) =>
    route.fulfill({ json: {} }),
  );
  const create = page.getByRole("button", {
    name: "Créer la vidéo",
    exact: true,
  });
  await create.scrollIntoViewIfNeeded();
  const before = await page.evaluate(() => scrollY);
  expect(before).toBeGreaterThan(500);
  await create.click();
  await expect.poll(() => state.project.stage).toBe("ready");
  await expect
    .poll(() => page.evaluate(() => scrollY))
    .toBeGreaterThan(before - 80);
  await expect(page).toHaveURL(/\/projets\/fixture$/);
});
