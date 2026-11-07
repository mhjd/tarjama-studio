# Test privé du délai de création d'un pin long

**Résultat administrateur `tts-pin-6433784f` : PASS** sur le vrai client mTLS et la source de 315 186 658 octets : POST en 9,694 s, GET `ready`, commit, retrait sûr et GET `retired`, aucun appel Qwen, courtier revenu à zéro opération active. Les preuves sont privées. Le POST n'a pas dépassé 30 s : ce résultat confirme le contrat réel et son nettoyage, tandis que le cas de réponse tardive reste couvert par le test retardé hors réseau ; il ne prouve pas à lui seul un délai supérieur à 30 s sur le réseau réel.

Image de test uniquement, non déployée : `/srv/vps-storage/tts-release-build-20261105/long-pin-test-3012974.tar`, SHA256 `852b578b66ca79f7d07a83ddcefe15a2a029bab3ea3a1c2e21a9b29078bae27e`, ID Docker `sha256:d43c06529f52570c10292fef8a65b98dfc5f57aac8cc94ea4944c92096cf3d92`. Binaire `/recovery-test` SHA256 `fa21821b2d54230af5b44afbdb3b11682d1cf85ecab59f85553c7be8bcbd2ad7`. Commit `3012974`. L'image démarre en UID/GID 10001 et le test est ignoré sans opt-in ; un SKIP n'est pas un PASS réel.

Le test appelle directement `IsolatedClient.json` et la même méthode `POST /v1/pins` que le worker, puis vérifie les reçus par GET, commit et retrait sûr `retire-safe-v1` jusqu'à la tombe `retired`. Il n'utilise ni PostgreSQL, ni Qwen, ni projet utilisateur. Source fixe privée `137c057111f14904aba9086d91713665.mp4`, taille 315186658, SHA256 `81eb39de20e5bd422be10f984a70e620f6b59fa12a65191c8243f9f35b8d54fa`, génération 1 ; courtier candidat `https://10.42.0.1:40007` exclusivement. Créer pour l'essai un pin et des identités propriétaire/projet synthétiques distincts ; ne toucher à aucun pin du pilote.

Dans un pod restricted isolé, sans privilèges, monter l'identité mTLS du candidat en lecture seule sous `/run/tarjama-pin-candidate/{token,server.crt,client.crt,client.key}` et un journal durable privé inscriptible. Utiliser les variables `TARJAMA_LONG_PIN_LIVE=confirmed-private-qualification`, `TARJAMA_LONG_PIN_KEY`, `TARJAMA_LONG_PIN_OWNER`, `TARJAMA_LONG_PIN_PROJECT` (trois IDs nouveaux 32 hex) et `TARJAMA_PIN_JOURNAL_DIR` (chemin absolu du journal). Commande :

```text
/recovery-test -test.run=^TestPrivateLongPinRealClient$ -test.v -test.timeout=8m
```

L'intention est fsync dans le journal avant le POST. Sur timeout ou échec, ne pas rejouer le test qui refuse l'écrasement : conserver le journal, examiner l'état et réconcilier le seul pin, en respectant la tombe d'annulation si nécessaire. Un GET 404 ne prouve pas qu'une création en vol a été annulée. Sur succès, vérifier `PASS_PRIVATE_LONG_PIN_REAL_CLIENT` et relever `post_ms`, `over_30_seconds`, état retired et réserves. Un succès réel en moins de 30 s ne démontre pas le comportement au-delà de 30 s ; le test contrôlé retardé hors réseau démontre le délai spécialisé mais ne remplace pas un essai mTLS lent. Ne pas affaiblir TLS, les quotas ni les gardes pour provoquer une attente.
