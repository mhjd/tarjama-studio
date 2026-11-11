# Point de reprise du découpage Qwen — 11 novembre 2026

Production rétablie selon le reçu administrateur : six services prêts et HTTPS 200 à 07:34 UTC. Les travaux ci-dessous restent candidats, sans compilation, migration, activation ni lancement de worker. La réservation de ressources est attendue ; les marges annoncées sont de 10,5 Gio sur le principal et 15 Gio sur l'annexe. Aucun nettoyage de VibeProve n'est effectué par Tarjama.

## Code préparé, non qualifié

- `dubbing_context_tree.go` : arbre de sous-parties borné à six niveaux, intervalles d'octets contigus, texte et timestamps du parent préservés, identités déterministes indépendantes des tokens de reprise, états séparant sortie durable et ACK. Les motifs `context_exhausted` et `generation_limit` restent distincts. Les autres catégories ne déclenchent pas de subdivision.
- Une sortie candidate exige une fin `eos`, un compteur de frames présent et strictement compris entre 0 et 768. Cela ne constitue pas une qualification du contrat de succès réel ; le contrôle doit être alimenté par un reçu authentifié avant raccordement.
- `dubbing_context_store.go` et migration candidate 025 : stockage révisionné, verrouillage du job/projet, contrôle du bail, de la version/génération et de l'ordinal courant. Le stockage n'écrit ni dans `dubbing_units` ni dans le document du projet. Les checkpoints parents déjà validés sont refusés en écriture. Une réponse perdue peut être rejouée avec la même révision et les mêmes données.
- `contextRunnerPayload` : conservation des octets et ajout du LF que le runner candidat retire une seule fois, à qualifier avec `--no-escape`.
- `contextUsageFromCount` : séparation des tokens enveloppés et du surcoût du prompt pour éviter de compter le texte deux fois. Réservation de frames et marge EOS obligatoires, jamais déduites du nombre de caractères.

Les tests source couvrent sérialisation/reprise, refus de troncature, motifs distincts, ordre, limites, transitions commit/ACK séparées, révisions périmées et annulation. Ils sont **écrits mais non compilés ni exécutés**. Seuls le formatage/parsing par gofmt et `git diff --check` ont été effectués dans cette phase.

## Dépendances et suite exacte

1. Attendre la réservation avant compilation. Exécuter les tests `TestContextTree`, `TestContextParentKey`, `TestContextRunnerPayload`, `TestContextUsageCount` et `TestDubbingContext` sur cache/temporaire réservés, sous surveillance disque ; aucune image à construire avant ces contrôles.
2. Exécuter `TestDubbingContextStoreFencesAndReplay` sur PostgreSQL jetable avec la migration 025, puis compléter les tests de vraie interruption après commit, changement de génération et conservation de 142 unités. Ne pas appliquer 025 sur le banc réel à ce stade.
3. Qualifier la paire tokenizer/runner épinglée avec les mêmes octets et `--no-escape`. Le comptage vocabulaire et le signal structuré restent candidats. L'observation réelle `202 + 3 + 563 = 768` explique le premier épuisement ; l'essai en 1536 interrompu par garde mémoire ne valide pas ce contexte.
4. Définir et qualifier le reçu de fin complète et les événements de dépassement, liés au job/profil/image. Refuser compteur absent, limite atteinte, diagnostic inconnu ou texte ambigu. Préserver les diagnostics avant toute décision d'ACK.
5. Raccorder l'exécuteur des sous-parties au worker, leurs opérations distantes et l'assemblage ordonné de leurs WAV, puis aligner le texte complet du paragraphe. La logique préparée n'est pas encore appelée par le worker. La réconciliation des diagnostics, l'assemblage et la publication du checkpoint parent demandent encore des contrôles transactionnels et des tests.

Le candidat ne constitue donc pas encore un parcours de découpage fonctionnel. Les 142 checkpoints et les preuves du précédent échec restent intacts. La modification administrative préexistante de `prepare_exit1_admin.py` est conservée séparément et ne doit pas être incluse dans ce travail.
