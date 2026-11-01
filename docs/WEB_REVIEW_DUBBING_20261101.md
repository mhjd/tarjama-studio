# Page de travail unique et préparation du doublage — 1er novembre 2026

État : candidate locale sur `web-vps`, base `60749a3`. Aucun déploiement, aucune
migration sur la base active, aucun appel IA payant ni génération utilisateur.
Les prototypes du Mac ont été lus au commit `3a57a42` de
`origin/tts-local-experiments` ; aucune fusion globale n'a été effectuée.

## Changements utilisables dans la candidate

Chaque projet a une seule URL `/projets/{id}`. Les anciennes URL par étape sont
acceptées et redirigées vers cette page. Les barrières du backend restent en
place : pas d'arabe brut modifiable pendant la correction automatique, pas de
français partiellement traduit proposé à la relecture et pas d'export d'une
traduction incomplète. La traduction suit automatiquement la correction arabe.
Les retouches arabes ultérieures conservent le français, sans retraduction implicite.

La relecture regroupe les textes avec **S1 du web**, le même partitionnement que
l'export français, à la résolution source (1920×1080 en repli sans dimensions).
Les identifiants, textes et timecodes stockés ne sont jamais fusionnés ni
redistribués. Un groupe affiche les textes joints ; « Modifier les textes »
ouvre ses segments constitutifs avec leurs propres timecodes. La sauvegarde
reste sur blur, et quitter l'édition ou exporter attend les saisies et sauvegardes
en cours, y compris la composition clavier. Une indisponibilité du regroupement
laisse accessibles les champs individuels avec un message explicite.

Les exports vidéo originale sous-titrée et SRT français sont en bas de la même
page ; un lien y conduit directement. L'export attend l'enregistrement et valide
la version courante côté serveur. Qualité choisie, état occupé et versions des
rendus restent pris en compte. Le lecteur sert également à la relecture après
un export. La récupération d'un média expiré reste possible pour écouter ;
« Créer la vidéo » effectue sa propre récupération implicitement.

Le compte comporte trois **candidates** de voix et conserve le choix par identité,
avec 4482 par défaut. La case « Ajouter une version doublée » est visible mais
**désactivée côté serveur** tant que la qualification n'est pas terminée. Le
choix des trois clones n'est donc pas encore figé à l'écoute.

## Projets existants à la correction arabe

Le propriétaire demande expressément leur traduction lors du passage à la page
unique. Deux chemins complémentaires sont préparés :

- À l'ouverture, `POST prepare-review` fige l'arabe corrigé courant et met sa
  traduction en file normale. CSRF, identité et version attendue sont contrôlés.
- Un outil de reprise permet de mettre les projets arabes non encore ouverts en
  file par lots bornés. Il est **en mode rapport uniquement par défaut**. Un
  second passage ne duplique pas les traductions. Aucun français existant n'est
  écrasé, aucun projet brut/en correction ne saute la correction automatique.

Cette reprise n'a pas été exécutée sur les données réelles. Après autorisation
de publication et vérification de la sauvegarde/migration, préparer le rapport
avec la configuration DB administrée, puis autoriser explicitement la mise en
file. Ne pas injecter le DSN dans les arguments ou dans une preuve :

```sh
make web-review-backfill
make web-review-backfill REVIEW_BACKFILL_ARGS='--enqueue --limit 100'
```

Le second appel provoquera ensuite des appels IA par les workers ordinaires ;
il ne fait pas partie des tests de cette livraison. Examiner les états existants
avant de répéter un lot. Les projets restent ouvrables pendant l'attente ou un
échec fournisseur ; les textes sont conservés.

## Doublage : ce qui est préparé et ce qui manque

La migration additive `007_dubbing.sql` prépare préférences privées, travaux et
checkpoints par paragraphe. La file séparée attend le premier MP4, n'en retient
pas le lease et refuse un résultat périmé après retouche. Elle permet la reprise
par phase, l'annulation et une seule opération lourde globale. Aucun worker
public ne la consomme actuellement.

Les fonctions de recalage, mixage et alignement sont portées dans `web/dubbing/` :
voix naturelle, paragraphes aux frontières de phrases, introduction tenant compte
de la parole détectée, original discret, Whisper Base sur texte connu prise par
prise. Les légendes courtes doivent toujours être produites par S1 **après** cet
alignement. Le pont CLI ancien n'est pas substitué à S1.

Restent à réaliser après accès aux actifs/profil isolé : driver du courtier,
qualification réelle Qwen/Whisper et des trois clones, mesure complète à plusieurs
charges CPU, rendu sous-titré aligné de bout en bout, second téléchargement privé,
nettoyage/rétention opérationnels, estimation de file et de temps restant reliée
aux observations. Un calcul d'estimation préparatoire s'abstient tant qu'il n'a
pas trois mesures comparables par phase ; la mesure TTS seule du 18 octobre ne
suffit pas. Aucune accélération linéaire à 6 CPU n'est présumée.

Le disque principal était à ~90 % au contrôle initial ; aucun modèle n'a été
chargé dessus. Les modèles et le build du précédent essai VPS ne sont pas
accessibles à ce compte. Cela empêche de certifier la faisabilité complète et la
qualité des voix, sans empêcher la préparation de la relecture.

La demande administrateur est regroupée dans
[DUBBING_ADMIN_REQUEST_20261101.md](DUBBING_ADMIN_REQUEST_20261101.md).
Le contrat technique et les limites exactes sont dans
[web/dubbing/README.md](../web/dubbing/README.md).

## Voix et licences

Qwen3-TTS Base est annoncé sous Apache-2.0. Les trois références CML-TTS/fr de
Kyutai sont annoncées sous CC-BY-4.0 ; le traitement enhanced est attribué à
ai-coustics dans la documentation upstream. Révision épinglée :
`323332d33f997de8394f24a193e1a76df720e01a`. Les métadonnées du futur MP4 portent les
crédits, l'URL de la référence, sa licence et l'indication de synthèse. Les WAV,
leurs empreintes et leurs textes de conditionnement restent à qualifier lors de
l'accès aux actifs ; les références n'ont pas été téléchargées dans cet essai.
Une licence du corpus ne démontre pas à elle seule l'absence de toute contrainte
sur la voix d'une personne ; ne pas promettre une validation juridique indépendante.

Sources : [Qwen Base](https://huggingface.co/Qwen/Qwen3-TTS-12Hz-1.7B-Base),
[Kyutai épinglé](https://huggingface.co/kyutai/tts-voices/blob/323332d33f997de8394f24a193e1a76df720e01a/README.md),
[CML-TTS](https://www.openslr.org/146/).

## Traduction

Version `translation-v6-familiar-formulas`. Seul un bloc est ajouté à la consigne
de base : translittération familière des formules usuelles si elle aide le public
visé, conservation des nuances/marques de respect présentes ; traduction française
maintenue pour les explications et termes ordinaires. Aucun ajout systématique de
formule. `quran_fr`, modèle, raisonnement et absence d'outils Internet sont conservés.
Les compléments personnels restent séparés et inchangés.

Les cas variés sont dans
`web/review/dubbing-20261101/translation-cases/cases.json` ; les tests vérifient
l'intégrité du prompt et de sa copie embarquée. Ils **ne sont pas une évaluation
linguistique de nouvelles réponses de modèle** : aucune requête payante effectuée.

## Qualification et publication

Les tests emploient uniquement une DB PostgreSQL jetable, des identités de test,
un fournisseur IA simulé et des médias synthétiques. Les tests FFmpeg encodent
réellement et vérifient le décodage ; ils ne mesurent ni Qwen, ni Whisper réel,
ni l'intelligibilité, ni le toucher/clavier d'un téléphone physique.

Le backend et le frontend de cette candidate doivent être construits ensemble :
ne pas employer la cible historique `web-ui-release-build` avec son ancien
backend, qui ne porte pas les nouveaux endpoints de relecture.

Avant publication : revue visuelle, sauvegarde et migration 007 via la procédure
administrée, maintien des correctifs Groq et du canal YouTube, puis reprise
contrôlée des traductions manquantes. Ne pas reprendre une ancienne recette ni
activer le doublage sur la seule foi des tests synthétiques.

Résultats finaux : 105 tests navigateur, 272 cas studio Go (sous-cas inclus),
9 tests préparatoires dont FFmpeg réel et 3 tests du prompt réussis ; TypeScript,
Vite, build Go et vet réussis. Aucun détecteur de races Go ni modèle réel Qwen/
Whisper exécuté dans cette campagne. Preuves et aperçus :
[rapport de qualification](../web/review/dubbing-20261101/README.md).
