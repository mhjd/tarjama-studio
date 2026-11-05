# Contrat manquant : retrait sûr d'une source après annulation

## Problème observé côté application

Le 5 novembre, l'annulation d'une synthèse et son acquittement ont réussi sur le courtier de test. Cet essai ne possédait pas de source épinglée. Dans le chemin direct, `SourcePinCoordinator.ReconcilePending` ne retire volontairement un pin de travail annulé ni quand un projet est supprimé : l'état `cancelled` en base n'établit pas que le courtier a arrêté tous les conteneurs qui lisent la copie, ni qu'une création réseau retardée ne pourra plus la référencer. Les opérations de fenêtres source et de rendu ont en outre des réconciliateurs spécialisés ; `retired` sur une seule opération Qwen n'établit pas l'arrêt de l'ensemble. Garder la copie est sûr pour les données, mais laisse une réservation et bloque un nettoyage automatique complet.

## Proposition pour le courtier permanent, à qualifier avant raccordement

Pour un pin appartenant à un job déterminé, fournir une décision de retrait **durable et idempotente** avec les propriétés suivantes :

1. L'intention de fermeture est persistée avant réponse et sérialisée avec l'admission de toute opération consommant ce pin. À partir de cette décision, toute création tardive ou répétée d'opération non déjà terminale référant ce pin est refusée, y compris après redémarrage, réponse perdue ou suppression du projet applicatif. Aucun chemin fourni par le client.
2. Le courtier annule ou attend explicitement tous les consommateurs déjà admis (source-window, rendu et tout autre profil utilisant le pin). Il répond `202` tant qu'une admission, un conteneur ou un montage peut encore consommer la source. Il ne retire pas la copie tant que ce point n'est pas prouvé. Les autres ressources et consommateurs d'autres pins ne sont pas affectés.
3. Une réponse terminale `200` signifie : refus durable de toute admission ultérieure avec ce pin, tous ses consommateurs effectivement terminés et montages fermés, copie privée retirée, réservation libérée et état de retrait durable. Une répétition est idempotente ; une panne entre tombe, arrêt et retrait reprend sans exposer de fichier partiel. `404` seul n'établit pas cette garantie. Si l'API actuelle ne garantit pas ces propriétés pour `POST /v1/pins/ID/retire`, ne pas lui attribuer cette signification : introduire une opération versionnée distincte documentée.
4. Le reçu doit porter l'identifiant opaque du pin et l'état ; il ne contient ni chemins, token ni contenu privé. Il est lié à l'identité et au tenant de l'opération. Durée de conservation des tombes au moins égale à la durée possible de reprise de toutes les requêtes et des preuves applicatives ; préciser la politique et éviter la réutilisation d'un identifiant.

Côté worker, persister `retire_requested` après l'annulation durable, invoquer le contrat puis ne marquer `retired` qu'après la réponse terminale ; rejouer après SIGKILL et réponses perdues. La décision doit rester accessible après suppression du projet. L'application continuera de réconcilier indépendamment handoffs et diagnostics avant ACK ; le retrait de la source ne doit pas être assimilé à un acquittement de sortie.

## Tests nécessaires, tous hors production

Avec une source synthétique privée et PostgreSQL isolé : interruption avant admission, pendant copie/fenêtre/rendu, simultanéité admission/retrait, réponse perdue, SIGKILL entre tombe et arrêt puis entre arrêt et retrait, redémarrage courtier, double retrait, remplacement/suppression projet et double appel tardif. Vérifier `202` pendant un consommateur actif, refus d'admission tardive, libération physique uniquement après arrêt, sécurité des autres pins, et remise en cohérence en base. Conserver diagnostics et reçus avant tout ACK. La vérification du courtier doit porter sur son namespace de montages et ses processus réels ; une simple lecture des états SQL applicatifs ne suffit pas.

Il s'agit d'une **proposition non installée**, pas d'une autorisation d'élargir les permissions ni d'une preuve que l'API actuelle satisfait ce contrat.

## Candidate applicative de protocole

La candidate Go contient un chemin strict **désactivé dans la fabrique du worker** (`SourcePinCoordinator.SafeRetirement`, uniquement pour qualification). Elle propose `POST /v1/pins/{id}/retire-safe-v1`, sans corps, et n'accepte comme preuve terminale que HTTP 200 avec JSON exact `{"id":"<id du pin>","state":"retired"}`. HTTP 202, 204, 404, une réponse invalide, un autre identifiant ou une perte réseau conservent `retire_requested` pour reprise. Le worker persiste la décision avant l'appel ; la décision distante doit bloquer les créations tardives comme décrit ci-dessus. Le nom et le reçu sont une **proposition à confirmer avec l'administrateur** : si le profil candidat utilise d'autres valeurs, adapter et requalifier plutôt que supposer une compatibilité. Le chemin de production reste inchangé et n'autorise pas le retrait des pins annulés.

Tests Go/PostgreSQL isolés et courtier simulé : job actif conservé, intention persistée avant appel, 202 non terminal, reprise après délai, refus des reçus absents, malformés ou incohérents. Ces tests ne prouvent pas la terminaison des consommateurs, la tombe ou la libération physique sur le courtier réel ; le contrat de l'administrateur doit les établir avant toute activation.
