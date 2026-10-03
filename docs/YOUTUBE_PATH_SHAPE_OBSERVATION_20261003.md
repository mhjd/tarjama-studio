# Observation structurelle du chemin BotGuard — 3 octobre 2026

## But et périmètre

La passation administrateur `PATH_OBSERVATION_RESULT_20261003.md` rapporte une observation réelle de classe `other`, sans query ni fragment. Le schéma v2 ne permet pas de connaître le motif. Cette candidate ajoute uniquement une description structurelle filtrée : elle ne prétend pas expliquer rétroactivement cette observation.

La grammaire `google_bg_js_v1` reste inchangée : `/js/bg/[A-Za-z0-9_-]{1,256}\.js`. Aucune récupération d’interpréteur, exécution de celui-ci, génération de token, récupération média, modification de recette ou permission réseau. L’arrêt avant le fetch reste obligatoire, y compris si le chemin correspond à la grammaire.

## Schéma fermé v3

Le diagnostic passe à `diagnostic_version: 3`. L’événement Node passe à `schema_version: 3`. Les champs existants sont conservés ; `path_shape` contient exactement les huit champs suivants :

| Champ | Valeurs |
| --- | --- |
| `canonicality` | canonical, too_long, non_ascii_or_space, encoded, backslash, query_or_fragment, authority_mismatch, repeated_slash, dot_segment |
| `authority_exact` | booléen : origine brute exactement `https://www.google.com`, sans port ni userinfo |
| `prefix_expected` | booléen : préfixe `/js/bg/` |
| `suffix_js` | booléen : suffixe `.js` |
| `segment_count` | unavailable, zero, one, two, three, four, five_or_more |
| `variable_length` | unavailable, empty, 1_64, 65_256, 257_1024, over_1024 |
| `variable_charset` | unavailable, empty, allowed, disallowed |
| `rejection_reason` | none, noncanonical, anti_bot, prefix_mismatch, segment_count, suffix_mismatch, variable_empty, variable_too_long, variable_charset |

Les contrôles portent sur la chaîne brute, avant toute normalisation URL. La canonicalité retient le premier motif dans l’ordre du tableau. Le motif de rejet retient d’abord la non-canonicalité, puis anti_bot, préfixe, nombre de segments, suffixe, segment vide, longueur et alphabet. La partie variable n’est analysée que sous le préfixe attendu, sans sous-segment supplémentaire ; le suffixe `.js` est retiré quand présent. Aucun caractère variable, nombre exact, longueur exacte ou empreinte de chemin n’est émis.

Le validateur refuse champs supplémentaires, valeurs libres, mauvais types, clés JSON dupliquées et incohérences de classe principales. Les observations sont limitées à quatre événements dédupliqués. La sortie publique ne reprend jamais le stderr brut. Il s’agit d’une télémétrie produite par le code candidat, pas d’une attestation indépendante du chemin.

Exemple **synthétique**, sans chemin réel :

```json
{"canonicality":"canonical","authority_exact":true,"prefix_expected":true,"suffix_js":false,"segment_count":"three","variable_length":"1_64","variable_charset":"allowed","rejection_reason":"suffix_mismatch"}
```

Les classes sont volontairement grossières. Un échec de préfixe ne révèle pas le préfixe alternatif. Ce résultat peut nécessiter une revue supplémentaire ciblée ; il ne justifie jamais un wildcard ou une autorisation automatique.

## Candidate immuable

Image importée dans le cache, sans activation :

```text
preview.local/atelier/media@sha256:ea325b3a1143fbe8aca194a1659ee3819c5fa6951484fb121794666a972d6019
```

Docker image ID :

```text
sha256:47f2edff0896b29191431e5d3103e5c2a6bade1520820ac3061ed7d435f476a0
```

Plateforme linux/amd64, UID 10002:10002. Entrypoint fixe, sans argument :

```text
/usr/local/yt-dlp/bin/python3 /app/admin/bgutil-observe.py
```

Versions et confinement inchangés depuis la candidate précédente. Le profil administrateur reste distinct de la production. Les outils présents dans l’image ne doivent pas être invoqués via une commande libre.

## Vérification hors réseau

**32 tests réussis en 8,054 secondes**, dans un conteneur `--network none`, lecture seule, capabilities supprimées, no-new-privileges et limites CPU/mémoire/PID/fichiers. La matrice structurelle comporte 18 fixtures ; les tests vérifient également le schéma fermé, les classes et l’absence de marqueurs sensibles dans les sorties. Le test de challenge utilise une réponse simulée et vérifie l’arrêt avant récupération d’interpréteur.

Construction et vérification reproductibles :

```sh
make web-bgutil-observation-image
make web-bgutil-observation-test
```

Sur ce VPS sans make système, utiliser `web/.cache/make` pour ces mêmes cibles. Preuves locales : `web/.cache/bgutil-path-shape-20261003/` : build.log, tests.log, image-inspect.json, import.json et source-sha256.json. Les empreintes concernent exclusivement le code, jamais une URL ou un challenge.

## Suite administrateur

1. Relire le schéma v3 et adapter le validateur strict du courtier séparé ainsi que sa fixture synthétique.
2. Qualifier hors réseau la collecte, la conservation avant ACK et le nettoyage avec le digest ci-dessus.
3. Attendre l’autorisation distincte d’une éventuelle observation réseau limitée. Ne pas rejouer implicitement l’essai précédent.
4. Conserver le filtre exact vide et l’interdiction du CONNECT Google ; aucun fetch n’est requis pour cette observation.
5. Examiner uniquement le diagnostic filtré avant toute proposition de grammaire positive.

Le récupérateur ciblé reste non implémenté et non activé. La production et les protections réseau restent inchangées.
