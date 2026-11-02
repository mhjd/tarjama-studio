# Demande administrateur : profils isolés de rendu et d'assemblage

Le courtier mTLS de qualification Qwen/Whisper fonctionne depuis le VPS. L'adaptateur Go candidat a été testé avec ces deux profils, mais l'option applicative n'est ni activée ni déployée. Références : `docs/DUBBING_MTLS_QUALIFICATION_20261102.md`, `docs/DUBBING_BROKER_CONTRACT_DRAFT_20261101.md`.

Merci de préparer, sans toucher à la production, un environnement privé de qualification pour les étapes suivantes, en une livraison :

1. Un profil de **rendu par unité** et son image immuable, avec FFmpeg, VAD WebRTC et le moteur S1 du web ; fixer les noms et limites des fichiers d'entrée/sortie, les empreintes et la recette. Prévoir des entrées isolées en lecture seule, un quota réel de temporaires, des bornes CPU/RAM/processus/durée, et le nettoyage après succès, annulation, panne ou timeout. Le programme de qualification actuel ne constitue pas encore une image de profil prête à installer ; coordonner ses arguments et les formats avec Tarjama avant construction.
2. Le profil expérimental d'**assemblage de trois unités** proposé dans `ASSEMBLAGE-20261102.md`, à partir de `web/dubbing/assemble_profile.py` ; vérifier la somme des maxima de transfert, la réservation physique, l'image et les dépendances, l'annulation et l'exclusion durable avec les autres opérations TTS. Il s'agit d'un essai borné, non d'une capacité pour une vidéo d'une heure.
3. Un accès de qualification depuis un worker isolé, ou un moyen administré équivalent, avec mTLS et tenant distinct ; vérifier refus sans certificat, mauvais certificat/jeton et autre pod, sans ouvrir la production. Indiquer les paramètres non secrets et la localisation de l'identité éphémère.
4. Qualifier la conservation durable des identifiants et une journalisation bornée du motif d'annulation (demande explicite, seuil mémoire/disque ou mesure indisponible). L'annulation initiale reste de cause inconnue ; ne pas la déclarer corrigée.

Conserver les limites et protections actuelles. Ne pas activer le doublage ni lancer de traitements utilisateurs. Après cette préparation, Tarjama devra encore raccorder les phases de rendu/assemblage au worker, prévoir la réconciliation et l'annulation, puis qualifier les parcours réels et les vidéos longues avant toute demande de publication.
