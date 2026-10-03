# Préfixes d’interpréteur BotGuard — revue upstream du 3 octobre 2026

## Résultat et conclusion

Passation lue : `/home/codex/.tarjama-youtube-admin-20261001/PATH_SHAPE_RESULT_20261003.md`.
Le résultat réel est canonique, origine exacte, trois segments et suffixe `.js`, mais son préfixe ne correspond pas à `/js/bg/`. Il ne révèle pas le préfixe effectivement utilisé.

**Proposition : distinguer la famille exacte `/js/th/` dans une classification d’observation, en plus de `/js/bg/`.** `/js/th/` est documenté dans les rapports upstream du fournisseur utilisé. Ce n’est pas une autorisation de récupération, ni la confirmation de cette famille dans notre observation réelle.

## Sources et niveau de preuve

1. Archive épinglée de bgutil-ytdlp-pot-provider, commit `37169ee2656e08c5c2e5dc9df4c598c0cb4c88a8`, SHA256 `aa92bac728aebe2d3dbf2081b27523da95ef0fbc6a97540b44b398ba5383ccc6`, examinée directement hors réseau. Dans `server/src/session_manager.ts`, lignes 363–369, l’URL est lue dans `challenge.interpreterUrl.privateDoNotAccessOrElseTrustedResourceUrlWrappedValue`, puis préfixée par `https:`. Aucun préfixe `/js/bg/` ou `/js/th/` n’est codé dans cette fonction. [Source épinglée](https://github.com/Brainicism/bgutil-ytdlp-pot-provider/blob/37169ee2656e08c5c2e5dc9df4c598c0cb4c88a8/server/src/session_manager.ts#L363).
2. Paquet local `bgutils-js` 4.0.3, archive SHA256 `4ae4a52040c5b3a77452ccf5fa7c2edeee36bbfc84e37943ad9b61d85293bb9b`. `dist/core/ChallengeFetcher.js`, `parseChallengeData`, extrait l’URL enveloppée du challenge sans grammaire de préfixe. Le [README upstream](https://github.com/LuanRT/BgUtils#initialization-process) décrit également une URL fournie par le challenge. Cela explique pourquoi notre grammaire initiale n’est pas un contrat upstream exhaustif.
3. [Issue upstream #164](https://github.com/Brainicism/bgutil-ytdlp-pot-provider/issues/164), ouverte le 2 octobre 2025 : rapport utilisateur du fournisseur 1.2.2, chemin d’interpréteur de famille `/js/th/` dans la pile de récupération du challenge depuis la page. Il s’agit d’un témoignage technique upstream, pas d’une garantie Google.
4. [Issue upstream #239](https://github.com/Brainicism/bgutil-ytdlp-pot-provider/issues/239), ouverte le 6 juillet 2026 : rapport utilisateur du fournisseur 1.3.1, même famille `/js/th/` lors d’un problème de proxy. Cette seconde observation étaye la famille indépendamment de notre résultat. Le défaut de proxy rapporté n’est pas établi comme cause de notre échec.

Les deux rapports établissent l’existence de `/js/th/`, pas un alphabet ni une longueur universels. Aucun chemin variable de ces rapports n’est recopié ici. Les sources épinglées sont dans `web/.cache/youtube-browser-research-20261001/`. Les pages GitHub ont été consultées comme documentation publique ; aucun endpoint BotGuard/YouTube n’a été interrogé pour cette revue.

## Classification fermée proposée

Ajouter un champ distinct `prefix_family`, sans changer silencieusement le sens de `prefix_expected` v3 :

| Valeur | Condition |
| --- | --- |
| `google_js_bg` | chaîne canonique sur l’origine exacte et chemin commençant exactement par `/js/bg/` |
| `google_js_th` | même contrôle, préfixe exact `/js/th/` |
| `anti_bot` | même contrôle, `/sorry` ou ses descendants |
| `noncanonical` | échec des contrôles bruts existants |
| `other` | tout autre préfixe canonique |

Aucun joker de répertoire, sous-domaine ou recherche libre de préfixe. `/js/threat/` et `/js/th` restent `other`. La famille seule ne constitue pas une grammaire de fichier : `/js/th/x/y.js` appartient à la famille mais doit échouer au contrôle de trois segments d’une future règle positive.

Pour une éventuelle candidate d’observation v4, conserver `path_class` et `grammar_id: google_bg_js_v1` actuels. Une URL `/js/th/` resterait donc `other` selon la grammaire v1, tout en devenant explicable via `prefix_family`. Analyser la longueur par classes et l’alphabet uniquement pour le segment suivant l’un des deux préfixes fixes, sans slash supplémentaire. Ne jamais publier segment, chemin, URL, challenge ou empreinte. Le validateur doit contrôler la cohérence entre famille, canonicalité et ancien `prefix_expected`.

Si une prochaine observation autorisée confirme `google_js_th`, avec un seul segment variable de 1 à 256 caractères dans `[A-Za-z0-9_-]` et le suffixe `.js`, on pourra proposer une règle séparée `google_th_js_v1` : `/js/th/[A-Za-z0-9_-]{1,256}\.js`. Ces bornes seraient un choix local conservateur à confirmer par la télémétrie, **pas une spécification upstream**. Ne pas ouvrir le réseau simplement parce que trois segments et `.js` sont présents.

## Vérification et suite

Un prototype de classification a passé **17 fixtures synthétiques hors réseau** : deux familles, préfixes proches, origine trompeuse, port explicite, userinfo, encodage, Unicode, query/fragment, segments `..`, slash répété et `/sorry`. Prototype : `web/.cache/bgutil-prefix-review-20261003/check_families.py`. Il ne récupère rien et n’est pas intégré à l’observateur actuel ; ces tests ne qualifient ni un fetcher ni une image v4.

Cette livraison est une proposition documentée, sans nouvelle image ni modification de l’observateur v3. Prochaine action administrateur : revue du champ fermé et de la provenance upstream. Après accord, préparer une candidate v4 et ses validations strictes hors réseau, puis seulement une observation limitée autorisée si nécessaire. Si la famille reste `other`, s’arrêter plutôt que deviner une troisième famille.

Aucun changement de recette, permissions, filtre ou production. Le récupérateur reste non implémenté/non activé ; `/sorry` demeure interdit.
