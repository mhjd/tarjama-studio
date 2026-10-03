# Téléchargement YouTube : responsabilité de bout en bout

Le 3 octobre 2026, le propriétaire demande que l'administrateur reprenne la
responsabilité de l'investigation, des corrections et des qualifications afin
d'obtenir une version fonctionnelle sans renvoi systématique à l'agent Tarjama.
Il autorise les modifications nécessaires du code candidat. L'agent Tarjama
examinera ensuite les changements et leurs preuves. Cette allocation ne change
pas les autorisations réseau ou de mise en production existantes.

## Point de reprise

Dépôt : `/home/codex/projects/tarjama-studio`, branche `web-vps`.
Dernière livraison qualifiée avant les modifications ci-dessous : `db492ec`.
Lire d'abord :
`/home/codex/.tarjama-youtube-admin-20261001/REAL_FETCH_RESULT_20261003.md`.

L'échec réel initial reste inconnu : le wrapper le masquait par
`provider_required`. La disponibilité du provider avait réussi hors réseau.
Il ne faut donc pas qualifier celui-ci d'indisponible lorsque le contrôle n'a
pas eu lieu, ni attribuer l'échec à YouTube ou au réseau sans preuve.

## Travail déjà préparé, NON qualifié

Les changements présents dans ce dépôt sont une base à terminer et à revoir,
pas une image prête à activer :

- `download_diagnostics.py` conserve le premier échec avec catégories fermées,
  étape terminale et faits HTTP/transport issus des exceptions typées. Les faits
  absents restent `unknown`. Aucun message ou URL libre ne doit être livré.
- `main.py` conserve le code de sortie yt-dlp, observe extraction/téléchargement
  et n'écrase plus un échec antérieur par l'absence du token.
- `getpot_tarjama.py` distingue `provider_availability_checked` de
  `provider_available`, conserve les échecs de disponibilité/invocation.
- `collector.py` attend le diagnostic version 4 avec ces nouveaux champs.
  Les tests existants ont été adaptés à ce schéma.

Seules la compilation syntaxique Python et `git diff --check` ont été exécutées
pour ces changements. La suite en conteneur n'a PAS été exécutée et aucune
nouvelle image n'a été construite ou importée. Vérifier particulièrement les
exceptions yt-dlp, les étapes terminales et la transmission au collecteur.
Ne pas utiliser le digest de l'ancienne image pour prétendre tester ce code.

## Livraison et qualification attendues

1. Terminer/revoir les corrections. Ajouter les tests d'échec avant le contrôle
   de disponibilité, pendant ce contrôle, après invocation et après token,
   jusqu'au collecteur. Vérifier que le premier diagnostic survit et qu'aucun
   marqueur sensible n'est divulgué. Préserver l'exigence du provider.
2. Construire et tester hors réseau, en respectant la marge disque et les
   constructions sérialisées : `make web-bgutil-client-image`, puis
   `make web-bgutil-client-test`. Si make est absent ici, utiliser
   `web/.cache/make` avec les mêmes cibles. Consigner commit, résultats, identité
   Docker et digest immuable importé avant toute qualification réelle.
3. Reprendre les essais réels sous les autorisations existantes. Réutiliser les
   outils administrateur et les sources déjà autorisées ; préserver limites,
   filtrage, TLS, WARP et diagnostics avant ACK. Si une autorisation nouvelle
   est indispensable, demander une seule approbation consolidée et précise.
4. Corriger et retester dans cette même investigation, sans rendre la main à
   Tarjama à chaque changement de code. Valider vidéo ET audio, assemblage,
   durée, décodage début/milieu/fin, puis Sirat selon le contrat existant.
5. Livrer un résultat consolidé : cause démontrée ou inconnue, changements et
   diff/commits, tests, images/digests, preuves filtrées, limites et nettoyage.
   Ne pas annoncer une résolution durable sur la seule base d'un succès isolé.

Aucune bascule publique, permission supplémentaire, suppression de preuve ou
modification des données utilisateur n'est implicitement autorisée par cette
passation. Conserver les protections actuelles ; les validations séparées
prévues dans les contrats administrateur restent applicables.

## Sujet séparé

Le problème de callback de connexion mobile est documenté dans
`docs/future/AUTHENTIFICATION_CALLBACK.md`. Sa cause n'est pas démontrée.
Il ne doit pas détourner l'investigation YouTube ; aucune donnée sensible du
lien de connexion fourni par le propriétaire n'a été copiée dans la note.
