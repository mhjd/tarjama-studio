# Qualification Groq Whisper — passation administrateur, 7 octobre 2026

Lire la passation finale /home/codex/qualifications/groq-whisper-20261007/HANDOFF-ADMIN.md
et le rapport fournisseur REPORT.md dans le même dossier. Les candidats rejetés
restent conservés comme preuves; ce document décrit la livraison recommandée.

## Résultat technique

20 appels réels distincts, tous HTTP200; 25 candidats vidéo tentés et 3480,980 s
d’audio envoyées (58 min environ). Toutes les vidéos acceptées durent moins de
360 s : plage 61,28–347,52 s; FLAC mesurés 61,2725–347,5125 s. Six éditeurs
arabophones initiaux et un reportage supplémentaire. Le script arabe et les
métadonnées de source ne certifient pas la langue acoustiquement; XtgJN0vFp28
reste suspect pour sa pauvreté vocale/musique. Aucun WER/CER ni test humain
exhaustif. Les résultats sont techniques, pas une garantie d’exactitude.

Replay du vrai package Go : ancien code 19/20, code actuel corrigé 20/20.
Un audio de 61,2725 s reçoit des timestamps Groq allant à 89,979996 s;
la récupération existante exclut trois mots hors audio et évite le refus.
Préparation/fusion/ValidateSegments ne bloquent aucune des vingt réponses.

## Décision sur les candidates

Ne pas appliquer evidence/candidate.patch ni candidate/admin-review.patch de
la qualification. Le contrôle strict des textes refuse quatre réponses réelles
(16/20 acceptées). Le repli sur le texte original passe techniquement 20/20 mais
supprime des phrases arabes lorsque les segments ne contiennent que des nombres.
Les versions segment/words ne sont pas des autorités acoustiques interchangeables.
La candidate de validation conserve exactement le comportement actuel : 20/20,
aucun changement textuel sur le corpus dans le replay à texte complet.

Cette branche ajoute uniquement des régressions : nombres seuls/répétés face
à une phrase arabe plus riche, et dépassement d’audio court reproduisant la
forme réelle. Aucun changement runtime, dépendance, modèle, fournisseur ni
protection. Go 1.27.1, tests ASR ciblés : 13 fonctions PASS, un test worker/PostgreSQL
non exécuté faute de base isolée (explicitement SKIP). L’intégration métier reste
à effectuer par Tarjama, sans appel fournisseur supplémentaire pour ces replays.

## Intégration et suite

Base de cette branche : 9ac44a0 (admin/asr-boundary-20261005), incluant 2725543,
le correctif de bornage déjà déployé par l’administrateur le 5 octobre. La branche
active web-vps est restée à 0f33c2d64acdcd760994d7ed152575d4a0530f53, sans fichier
modifié par cette intervention. Vérification effectuée : 2725543 n’est pas un ancêtre de web-vps. Intégrer
ce correctif, puis cette branche de régressions avant le prochain rebuild; ne pas redéployer un ancien
worker qui perdrait le correctif existant. Vérifier le contexte courant avant
cherry-pick. Ne pas déployer les branches expérimentales rejetées.

Faire valider par Tarjama les régressions et son test worker sur PostgreSQL
isolé, puis décider d’un signal de qualité pour les réponses incohérentes ou
les audios peu vocaux. Aucun gate arbitraire texte/mots ou filtre de phrases
génériques n’est autorisé par ce bilan. Ne pas relancer la campagne : replays
et FLAC/JSON sont déjà conservés, aucune consommation Groq supplémentaire requise.

## Corrections administrateur

Le helper de qualification avait conservé un ancien stopped au redémarrage,
traité à tort comme un arrêt actuel. Liveness/historique sont maintenant séparés,
les budgets conservés. Les pistes vidéo/audio séparées sont désormais raccordées
avant extraction FLAC, sans modification des profils de production. Les preuves
sont exposées en lecture seule dans le namespace de qualification, sans élargir
les permissions de l’annexe. Scripts administrés via Ansible; cinq régressions
hors réseau passent. Premier rapport et interventions intermédiaires archivés.
Aucune donnée de projet utilisateur, aucun appel OpenRouter/Gemini et aucun
déploiement ou changement de protections globales.
