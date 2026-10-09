# Démonstration de la personnalisation

Vidéos : `videos/ordinateur.mp4` et `videos/pixel.mp4`.
Elles montrent l’ouverture depuis Compte, l’ajout des deux consignes,
l’enregistrement, le rechargement, une modification suivie d’une navigation,
puis l’effacement et le retour aux champs vides.

Application réelle et PostgreSQL isolé, comptes synthétiques. Les fournisseurs
IA de cet environnement sont simulés : coût OpenRouter/Groq nul. L’injection
côté serveur et l’identité exacte des requêtes sans personnalisation sont
vérifiées séparément par les tests HTTP et worker, sans évaluer la réponse d’un
modèle à ces consignes.

Ordinateur 1280 × 960 et viewport Pixel 412 × 915 sous Chromium.
La vidéo Pixel est recadrée à 412 × 914 pour l’encodage H.264.
Ce n’est pas un essai sur téléphone matériel. Les enregistrements sont courts,
issus des tests automatiques, sans son.

Tests navigateur : `playwright.log`, captures `desktop-instructions.png` et
`pixel-instructions.png`. Rapport technique : `docs/PERSONALIZATION_20261008.md`.
Fonctionnalité préparée, pas encore déployée.

## Vérification du 9 octobre

Les deux vidéos initiales incluent volontairement un clic sur « Effacer ces
consignes » en fin de parcours. Cet effacement ne vient pas de la sauvegarde.
Le test `saving keeps both instruction fields visible after save and reload`
vérifie explicitement que les deux textes restent dans les champs après chaque
sauvegarde et après rechargement : PASS. Vidéo sans clic d’effacement :
`videos/sauvegarde-sans-effacement.mp4`, viewport Pixel. Aucun appel IA.
