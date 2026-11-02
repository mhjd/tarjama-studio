# Qualification isolée du doublage : besoins ciblés

La candidate Tarjama reste désactivée ; aucune installation ou activation en production n'est demandée. La base est `web-vps`, après `cbebe4b`, et cette livraison ajoute `web/dubbing/assemble_units.py`. Le contrat de travail demeure `docs/DUBBING_BROKER_CONTRACT_DRAFT_20261101.md` ; la passation administrateur est `/home/codex/.vps-tts-qualification/CANDIDAT-COURTIER-20261102.md`.

## Ce qui a été vérifié

L'assembleur candidat consomme uniquement des fichiers privés `unit-NNNN.mp4` dans un ordre déterminé, vérifie taille/empreinte et compatibilité H.264/AAC, copie les flux avec FFmpeg, vérifie durée et décodage, puis publie atomiquement. Le plafond est actuellement 64 Mio par unité et 512 Mio au total et en sortie : ce sont des plafonds de test, pas une prise en charge démontrée d'une conférence. L'isolation et un quota disque physique restent indispensables ; la vérification de taille de sortie ne réserve pas l'espace nécessaire avant écriture.

Cinq tests hors réseau sur trois unités vidéo synthétiques passent : assemblage/décodage, empreinte incorrecte, interruption simulée, limite de sortie et formats incompatibles. L'image média existante a été exécutée avec 2 CPU, 512 Mio de mémoire, 128 processus et tmpfs de 512 Mio. Dix-huit tests de la bibliothèque passent dans cette image. Ces tests ne valident ni la synchronisation perceptible aux raccords, ni une panne réelle de machine, ni un assemblage d'une heure, ni le parcours applicatif complet. L'assembleur renseigne les crédits de la voix dans les métadonnées du MP4 ; leur accessibilité pour les utilisateurs et leur conformité à la distribution restent à qualifier.

## Demande ciblée à l'administrateur

1. Fournir un environnement de qualification **distinct du service actif**, avec listener mTLS privé et tenant de test dédié pour le worker isolé, accompagné de CA, identité et jeton injectés comme secrets éphémères ; qualifier les refus et l'absence d'exposition publique. Ne pas activer la capacité pour le worker de production ni relâcher la NetworkPolicy existante. Communiquer l'adresse privée, les noms exacts des profils et le contrat des entrées/sorties, sans transmettre les secrets dans la passation.
2. Installer dans ce seul environnement les profils candidats Qwen et Whisper à voix administrées, avec l'image, les modèles, options et références épinglés par digest. Conserver une opération à la fois, 2 CPU, limites mémoire/temps/processus existantes, seuil mémoire 3,5 Gio et réserve annexe 30 Gio. Prévoir la reprise par clé et les tombstones durables au-delà des 100 identifiants du profil d'essai ; documenter le comportement à saturation.
3. Convenir d'un profil de rendu/assemblage **avant installation**, à partir des scripts Tarjama et du vrai S1 : spécifier une image reproductible immuable, un protocole borné de fichiers, réservation atomique de place, contrôle des unités/horodatages, annulation du groupe de processus, nettoyage et reprise. Chiffrer l'espace maximal nécessaire, notamment coexistence de la source, des unités et du résultat, et vérifier sans compromettre les 30 Gio réservés. La capacité actuelle ne garantit pas le traitement d'une heure.
4. Ne lancer ni génération d'utilisateur ni activation publique. Une fois l'environnement prêt, Tarjama pourra terminer le driver, exécuter un parcours réel court et distinct, provoquer redémarrage/annulation et tester l'isolation et les résultats périmés, avant toute proposition de déploiement.

## État du raccordement Tarjama

Le transport mTLS et la clé idempotente sont préparés, ainsi que le mécanisme de bail/checkpoint ; le véritable exécuteur du worker, le résultat doublé téléchargeable, la réconciliation du courtier et l'estimation de file ne sont pas raccordés. Le profil de rendu ni l'image annoncés dans le contrat ne sont encore construits. Le bout en bout n'a pas réussi et le doublage ne doit pas être présenté comme fonctionnel.
