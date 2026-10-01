# Réimporter une vidéo YouTube expirée — 1 octobre 2026

## Comportement

Décision utilisateur : lorsqu’une source YouTube a expiré, permettre l’import
manuel dans le même projet, notamment si la récupération automatique échoue.
Lors de cet échec à l’export, présenter les deux voies : « Réessayer depuis
YouTube » et « Importer la vidéo depuis mon appareil ».

- Relecture : le lecteur manquant propose aussi « Importer la vidéo ».
- Export : la sélection de fichier est disponible dans le panneau vidéo,
  sans réintroduire un bouton de récupération automatique supplémentaire.
  « Créer la vidéo » continue de récupérer implicitement une source expirée.
- Après échec de récupération à l’export : message concis, bouton de réessai
  explicite depuis YouTube et option d’import manuel visible.
- Pendant récupération/export : pas d’import concurrent. Pendant l’envoi d’un
  fichier : commandes désactivées et verrou de projet côté serveur, même avant
  création du job de préparation. Les autres onglets ne peuvent pas lancer
  une récupération ou un export dans cette fenêtre.
- Le fichier réimporté est préparé par restore_prepare, sans téléchargement,
  transcription, nettoyage ni traduction supplémentaires. Textes, timestamps,
  versions et étape conservés. Les saisies en cours sont sauvegardées avant import.
- Le projet YouTube garde son lien et son mode : un import de secours ne force
  pas toutes les futures récupérations à être manuelles. Les projets créés
  depuis un fichier restent en mode fichier et gardent leur empreinte d’origine.

La limite existante de1Go reste appliquée. Le worker vérifie la durée (écart
maximum1s) et la couverture du dernier segment avant publication. Pour une
source YouTube sans empreinte d’origine, cela ne prouve pas l’identité visuelle
du contenu : l’utilisateur doit fournir la même vidéo, sans découpage.

## Implémentation

MediaRecovery exposes son champ de réimportation pour les deux modes. Editor
utilise le même PUT media/reimport depuis l’export et nomme le réessai YouTube
lorsque la source est encore absente. Le backend acceptait déjà la réimportation
d’une source YouTube expirée. Le verrou advisory par projet ajoute la protection
durant le streaming ; il se libère après l’import ou sur perte de connexion.
Worker conserve le mode de source lors de restore_prepare.

Pas de nouveau schéma, de migration ou de domaine réseau autorisé. Le profil
de téléchargement administré reste inchangé. Pour une mise en service ultérieure,
mettre à jour API/frontend et worker en préservant la recette publique active,
Keycloak, egress, données et profils isolés. Aucun déploiement effectué ici.

## Qualification

- Go race ciblé : réimport YouTube et fichier, conservation intégrale des textes,
  absence d’appels IA, possibilité future de récupération YouTube, refus des
  imports pendant queued/running/waiting_provider, verrou pendant upload,
  exclusion entre exports et récupérations ; PASS,5,664s.
- TypeScript/Vite : PASS.
- Suites UI récupération/export/import :13tests PASS (1,4min).
- Parcours final des deux solutions après échec, ordinateur1440px,
  iPhone393px et Pixel412px :6tests PASS (20,7s), puis rejoué sur le mode de
  source conservé (6PASS,20,6s). Les requêtes observées sont exclusivement le POST de retry
  puis le PUT de réimportation, sans nouveaux appels de traitement texte.

Tests navigateur avec réponses contrôlées, pas téléphones réels ni récupération
YouTube réelle. Aucun crédit IA consommé, aucun texte utilisateur modifié.
Preuves locales dans `web/.cache/youtube-reimport-20261001/`.
