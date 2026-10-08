# Internet retiré des agents Tarjama — 8 octobre 2026

Décision du propriétaire : conserver les références coraniques locales, retirer
Internet des appels agents de correction et de traduction. Implémentation
préparée sur `web-vps`, **pas encore déployée**.

## Comportement

Le runner partagé ne déclare plus `openrouter:web_search` ni
`openrouter:web_fetch`. Aucune extension/plugins de recherche native n'est
ajoutée. Sans corpus local, il demande une réponse sans outils. Avec le corpus,
il propose uniquement les outils locaux existants (`quran_fr`). Les continuations
conservent cette configuration : aucune réactivation en cas d'erreur locale,
de métadonnées d'usage absentes, ni de finalisation.

Les bornes existantes de correction/traduction sont conservées : six requêtes
maximum, cinq minutes par génération, huit recherches locales exécutées au
maximum, réponse JSON et IDs revalidés. Le modèle reste GPT-6 Luna medium.
Les fonctions de recherche web proposées spontanément par un modèle sont
rejetées avant toute exécution locale. Si le fournisseur rapporte malgré tout
une activité web serveur, la réponse est rejetée et les métadonnées de coût
conservées pour diagnostic ; cela ne peut pas rembourser une activité déjà
facturée par le fournisseur.

L'audit annonce `engine=local-only`. Les champs historiques de coût et d'usage
sont conservés pour la lecture des traces existantes. La commande historique
`research-check`, destinée à forcer une recherche payante, est désormais
explicitement désactivée avant lecture d'une clé ou appel réseau.

Il s'agit de retirer les capacités de recherche de l'agent, pas de couper le
réseau du service : OpenRouter, Groq, Keycloak et les téléchargements média
restent nécessaires. Aucune permission, protection, clé, recette ou données
utilisateur modifiées.

## Prompt de correction : constat initial, puis ajout autorisé

Le prompt effectivement utilisé est
`web/backend/internal/studio/prompts/cleanup.txt` (`cleanup-v2`), pas le vieux
prompt Markdown desktop `prompts/transcript_cleanup.md`.
Il mentionne les erreurs évidentes de reconnaissance, noms, ponctuation,
répétitions parasites et la conservation du sens/ton oral. En cas d'incertitude,
il demande de conserver les mots. **Aucune instruction explicite sur les
variantes phonétiques dialectales ou les confusions ض / ظ.**

À la demande du propriétaire, ce prompt et le prompt desktop restent strictement
inchangés. Empreinte du prompt web :
`ff33488d6c1e8da75e7975caf42746ccd99dc2b81100df4d054d2927a1f18c9e`.
Ses anciennes mentions des outils web et hadith restent donc présentes dans le
texte, mais ne confèrent aucun accès à ces outils. Le prompt de traduction
reste également inchangé ; une révision des consignes est distincte du retrait
technique et pourra suivre l'accord sur le prompt de correction.

Le propriétaire autorise ensuite deux ajouts ciblés, désormais dans `cleanup-v3` :
préserver les formes dialectales et orales, et exiger une confusion phonétique
plausible ainsi qu’un contexte cohérent pour une correction lexicale. Aucune
substitution systématique de lettres, aucune règle supplémentaire des quatre
proposées. La version auditée des nouveaux morceaux devient `cleanup-v3` ;
les checkpoints déjà terminés gardent leur version historique. Les autres
consignes et le prompt de traduction restent inchangés. Ce changement est
préparé sans déploiement ni appel IA ; son gain linguistique reste à mesurer.
Les tests simulés `TestCorrectionAndTranslationKeepLocalToolsWithoutInternet`
et `TestTranslationResearchAndProvenance` passent après cet ajout, ainsi que
`git diff --check`. Ils ne mesurent pas la qualité linguistique.

## Qualification

Tests sans appels payants : requêtes sans web pour modèles ordinaires/natifs,
correction et traduction avec recherche coranique locale et continuation,
arguments locaux invalides, plafond des boucles, réponse fournisseur déclarant
une activité web inattendue, refus des outils web/hadith non autorisés, audits
et validation des sorties. Build/vet et suite studio sur PostgreSQL isolé.
Suite studio : 255 résultats PASS, aucun FAIL ni SKIP.
Les preuves de qualification du 7 octobre sont conservées : nouveaux logs
sous `web/.cache/no-web-validation-20261008/`.

Le comparatif Haiku/Luna réalisé juste avant cette décision utilisait encore
Parallel : ses coûts sont des mesures historiques, pas les coûts après ce
retrait. Les nouvelles exécutions du même benchmark utilisent le runner local
uniquement. Les originaux de la comparaison ne sont pas modifiés.

Pour activer ce retrait en production : reconstruire les images web/worker
avec ce commit, en préservant le correctif Groq et le canal YouTube permanent,
puis suivre le processus de déploiement actuel après instruction séparée.
