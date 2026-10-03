# Refus au retour de connexion — signalement du 3 octobre 2026

Un utilisateur sur téléphone voit une page blanche avec « Connexion refusée. Recommencez la connexion. » au retour Keycloak. La cause précise n’est pas établie. Ne pas conserver l’URL callback fournie : elle contient un code d’autorisation et un état temporaires.

Le callback de `web/backend/internal/studio/auth.go` produit le même message pour un cookie absent/incohérent, un flux expiré/consommé, un échec d’échange du code, une vérification de token/nonce, ou un problème de création de session/base. La tentative expire après dix minutes ; le cookie unique `tarjama_login` peut être remplacé par une deuxième tentative dans le même navigateur. Ce sont des pistes, pas un diagnostic du signalement.

Travaux futurs :

- Ajouter des motifs serveur fermés et un identifiant de diagnostic sans code, état, cookie, token, URL complète ni données personnelles.
- Remplacer la réponse texte brute par une page mobile cohérente avec Tarjama, avec un bouton pour recommencer la connexion.
- Tester expiration pendant inscription, onglets concurrents, retour arrière/rechargement, cookie absent et erreur transitoire d’échange ; définir la reprise sans diminuer state, nonce, PKCE, signature, issuer ou audience.
- Examiner la durée du flux d’inscription et la gestion de tentatives concurrentes ; préserver les sessions de 24 h et l’isolation des identités.

Contournement utilisateur : repartir de `/sign-in` dans le même navigateur ; ne pas recharger/partager un callback déjà utilisé. Aucun correctif ni déploiement d’authentification effectué pour ce signalement.
