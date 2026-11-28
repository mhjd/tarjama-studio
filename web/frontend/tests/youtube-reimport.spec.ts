import type { Project } from "../src/api";
import { mockReviewSubtitles, waitForReview } from "./review-helpers";
import { test, expect } from "@playwright/test";

for (const width of [1440, 393, 412]) {
  for (const step of ["traduire", "exporter"]) {
    test(`expired YouTube accepts a file on ${step} at ${width}px`, async ({
      page,
    }) => {
      await page.setViewportSize({ width, height: 915 });
      await page.goto("/projets");
      await page.getByRole("button", { name: "Compte test alice" }).click();
      let restored = false;
      let automatic = false;
      let lastProject: Project;
      await mockReviewSubtitles(page, () => lastProject);
      const mutations: string[] = [];
      page.on("request", (request) => {
        if (request.method() !== "GET")
          mutations.push(
            `${request.method()} ${new URL(request.url()).pathname}`,
          );
      });
      await page.route("**/api/projects/fixture", async (route) => {
        const response = await route.fetch();
        const data = await response.json();
        Object.assign(data.project, {
          stage: "ready",
          translation_source: data.project.arabic_version,
          url: "https://www.youtube.com/watch?v=b1MKJ5gHig0",
          media_uploaded: false,
          ...(!restored ? { media: "", media_expired: true } : {}),
        });
        data.project.segments.forEach((segment: { french: string }) => {
          segment.french = "Ma traduction conservée.";
        });
        lastProject = data.project;
        data.jobs =
          step === "exporter" && !restored
            ? [
                {
                  id: "failed-export",
                  kind: "export_fr_low",
                  state: automatic ? "running" : "failed",
                  generation: data.project.generation,
                  source_version: data.project.version,
                  progress: 0,
                  message:
                    "YouTube bloque le téléchargement depuis le serveur.",
                },
              ]
            : [];
        await route.fulfill({ response, json: data });
      });
      await page.route(
        "**/api/projects/fixture/media/reimport",
        async (route) => {
          expect(route.request().method()).toBe("PUT");
          expect(route.request().postDataBuffer()?.toString()).toBe(
            "video originale synthétique",
          );
          restored = true;
          await route.fulfill({ json: lastProject });
        },
      );
      await page.route(
        "**/api/projects/fixture/jobs/failed-export/retry",
        async (route) => {
          automatic = true;
          await route.fulfill({ json: {} });
        },
      );
      await page.goto(`/projets/fixture/${step}`);
      if (step === "exporter") {
        await expect(
          page.getByText("La récupération depuis YouTube a échoué.", {
            exact: false,
          }),
        ).toBeVisible();
        await page
          .getByRole("button", {
            name: "Réessayer depuis YouTube",
            exact: true,
          })
          .click();
        await expect(
          page.getByRole("button", { name: "Création en cours…", exact: true }),
        ).toBeDisabled();
        await expect(page.locator('input[type="file"]')).toHaveCount(0);
        automatic = false;
        await expect(
          page.getByRole("button", {
            name: "Réessayer depuis YouTube",
            exact: true,
          }),
        ).toBeEnabled();
        await page
          .getByText("Importer la vidéo depuis mon appareil", { exact: true })
          .click();
      } else {
        await page
          .getByRole("button", { name: "Importer la vidéo", exact: true })
          .click();
      }
      const input = page.getByLabel(
        step === "exporter"
          ? "Sélectionnez la même vidéo originale"
          : "Réimporter la vidéo originale",
        { exact: true },
      );
      await input.setInputFiles({
        name: "original.mp4",
        mimeType: "video/mp4",
        buffer: Buffer.from("video originale synthétique"),
      });
      if (step === "exporter") {
        await expect(
          page.getByRole("button", { name: "Créer la vidéo", exact: true }),
        ).toBeEnabled();
        await expect(
          page.getByText("Importer la vidéo depuis mon appareil", {
            exact: true,
          }),
        ).toHaveCount(0);
      } else {
        await expect(
          page.getByRole("region", { name: "Lecteur vidéo", exact: true }),
        ).toBeVisible();
        await waitForReview(page);
        await expect(
          page.locator('.segments textarea[lang="fr"]').first(),
        ).toHaveValue("Ma traduction conservée.");
      }
      expect(mutations).toEqual([
        ...(step === "exporter"
          ? ["POST /api/projects/fixture/jobs/failed-export/retry"]
          : []),
        "PUT /api/projects/fixture/media/reimport",
      ]);
    });
  }
}
