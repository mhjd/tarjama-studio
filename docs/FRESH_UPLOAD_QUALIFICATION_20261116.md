# Entrée upload du harness frais — qualification privée uniquement

## Source et périmètre

Le checkout de cette extension est `/srv/vps-storage/tts-release-build-20261105/worktree-fresh-upload-20261116`, branche `codex/fresh-upload-qualification-20261116`, **base ae7095a5c2d208ee0187596cafa9d6f139fa6f45**. Le checkout auto-memory, web-vps et leurs travaux ne sont pas modifiés par cette livraison. Le patch est limité aux fichiers `fresh_pipeline*` privés, à la whitelist additive `download_trace.go` et à ses tests (copiés sans modification du correctif diagnostic déjà revu). Aucun changement de l'API publique, worker métier, runtime, configuration générale, migrations ou prompts. Les fichiers BG et les candidats de téléchargement d'autres agents ne sont pas intégrés.

Les images web/worker de release ae7095a restent inchangées. Le root construit **une seule image de qualification** avec le binaire livré dans `codex/bin`, pas une nouvelle release. Le reçu `FRESH_UPLOAD_DELIVERY_20261116.json` indique commit exact, checkout, source manifest/diff, binaire statique et SHA. L'arbre frontend reste `0778fcd458bbc279e93460f5975bc6414f9070b4` et son dist construit depuis 2ca reste celui validé par 107 tests UI.

## Option minimale et fermée

Ajouter seulement cette propriété au nouveau fichier de configuration privé du harness existant :

```json
"input_kind": "upload"
```

Tous les autres paramètres restent ceux validés par le root : run/namespace/DB/journal/checkpoints nouveaux et vides, budgets externes, réservations par phase, gardes, profils et identités par fichiers. `APP_MODE=test` obligatoire. `input_kind` absent ou `"url"` garde le chemin URL existant. Aucun champ de chemin/SHA/URL supplémentaire n'est permis : le décodeur JSON refuse les clés inconnues. Aucun flag d'upload dans l'application publique ou dans les configurations de release.

La seule entrée admise est **`/preloaded/sirat-source.mp4`**, fichier régulier en montage RO, exactement **315186658 octets**, SHA256 **`81eb39de20e5bd422be10f984a70e620f6b59fa12a65191c8243f9f35b8d54fa`**. Ouverture sans suivre de lien symbolique, validation taille/RO/SHA au prévol et nouvelle validation avant création du projet ; le même descripteur vérifié est ensuite envoyé, sans réouverture de chemin non vérifié. Le contexte peut interrompre le hash. Aucun modèle ou décodage n'est exécuté pour cette vérification.

Source rapportée par root : pin historique `5135f0a4287ac971be46056fb51c0055` committed, root:root 0444, H.264 1920×1080/AAC, 3612,829 s. Root a exposé sans copie `/srv/vps-storage/qualification-preload-20261116/sirat-source.mp4`, parent root:10001 0750 ; inode/droits/ctime/nlink historiques conservés. **Ne pas utiliser ce chemin hôte comme option du programme** : root monte le seul fichier vers le chemin fermé `/preloaded/sirat-source.mp4` dans le nouveau banc, en lecture seule. Aucun PV, montage ou changement de métadonnées effectué par l'agent. Le programme lit, ne chmod/chown/unlink jamais cette source.

## Chemin métier réutilisé

Le programme natif existant crée un nouveau projet via POST `/api/projects`, sans URL ; puis PUT `/api/projects/ID/media`, flux vidéo brut, Content-Length connu, même cookie/session/Origin/CSRF que les autres appels API du scénario. L'API ordinaire copie le flux dans son stockage privé, calcule son SHA et crée le job `prepare`. Le harness exige la réponse du bon projet, sans URL, stage preparing et SHA source attendu ; aucun job ni texte n'est injecté par SQL/Store.Mutate.

Le reste du harness est inchangé : `Worker.Once`, préparation réelle, Groq réel, correction/traduction courantes réelles sous budgets existants, validation structurelle explicite des textes par le scénario, premier MP4 réel disponible pendant la suite, puis vrai doublage/second MP4 et vérification externe isolée. Les prises/transcriptions/traductions antérieures ne sont jamais réemployées. Les deux MP4 et la durée1h doivent toujours passer les contrôles existants. Le root natif, pas un agent ni un nouveau framework, exécute la campagne.

Les rapports JSON contiennent **`input_kind="upload"`**, **`qualification_url_download=false`** et `input_media={path,size,sha256}`. Le Markdown courant et celui de l'attestation finale indiquent explicitement « Upload privé via API (téléchargement YouTube NON qualifié) ». L'attestation finale refuse une contradiction entre choix config, provenance et rapport. Les anciens rapports URL sans le nouveau champ sont interprétés comme l'ancien chemin URL, jamais comme un upload.

Login/OIDC/UI et revue linguistique humaine restent les bypasses du harness **déjà documentés**, pas de nouveaux contournements. La réutilisation d'un fichier préchargé contourne uniquement le téléchargement YouTube et est ajoutée aux limites du rapport. Un succès upload ne sera ni un succès YouTube, ni une preuve de chaîne 2h.

## Prévol et lancement, root uniquement plus tard

Même entrée native et programme root existants, sur une nouvelle campagne privée ; pas de modification de ses scripts par l'agent :

```text
<binary livré> fresh-pipeline-qualification preflight --config-file <nouveau fichier protégé>
<binary livré> fresh-pipeline-qualification run --config-file <même fichier protégé>
```

Les commandes ne sont pas exécutées ici. Le marker `PASS_FRESH_NATIVE_PREFLIGHT_NO_JOB` est inchangé ; en mode upload il implique aussi les vérifications du fichier fermé. Les contrôles de DB vide/migrations/namespace, cache vide, identité et budgets restent actifs. Si la source manque, n'est pas RO, a une mauvaise taille/SHA ou si le mode n'est pas test, refus avant tout traitement. La copie API ordinaire de 315 Mo est attendue et doit entrer dans la réservation de phase régulière existante ; aucun allègement de garde, de quota ou de coût fournisseur.

Le root adapte son builder au checkout et au binaire exacts du reçu, vérifie le diff restreint contre ae, prépare le PV RO et une seule image de qualification, puis garde ses gates fermées jusqu'à son propre prévol. Aucune compilation frontend, image construite/importée, migration réelle ou activation publique ici. L'infrastructure permanente et ses protections attendent toujours l'accord utilisateur distinct ; cette extension ne les change pas.

## Tests et limites

Tests ciblés sans fournisseurs : configurations fermées et défaut URL, refus mode production/développement, clés arbitraires rejetées, mauvais SHA/tailles/cancellation, branche de prévol, provenance et attestation anti-confusion URL/upload, contrôle du SHA renvoyé par API. La whitelist vidéo est testée avec champs filtrés et secrets synthétiques, sans requête YouTube.

PostgreSQL17 jetable, réseau NONE, aucun port hôte ni données réelles : upload via vraie API/auth, mauvais CSRF refusé, autre propriétaire refusé, un job prepare ordinaire et `Worker.Once` ; régression du scénario URL jusqu'à la gate de configuration doublage. Médias et fournisseurs **simulés dans ces tests** : cela ne prétend pas être le futur essai1h. La source réelle n'est pas montée dans le banc de tests ; son prévol positif taille/SHA/RO reste à exécuter par root avec le nouveau PV.

**YouTube reste bloquant pour la release de la fonction YouTube.** Root rapporte R4 avec399 AV1 puis248 VP9, HTTP403 et zéro octet tous deux, avant zéro Groq/OpenRouter/Qwen, nettoyage effectué et public HTTP200. Ces échecs et le travail BG séparé ne sont pas réparés ou requalifiés par un succès upload. Aucun appel fournisseur ou modèle lancé par cet agent.
