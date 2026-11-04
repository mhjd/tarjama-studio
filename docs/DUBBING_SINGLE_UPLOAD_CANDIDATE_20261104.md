# Candidat rendu : une piste FLAC jusqu'à 768 Mio

Image Docker locale `tarjama-direct-stream:voice-768-qualification-20261104`,
ID de contenu `sha256:00ab78ebe3b0dd6a68a0f7fa255d59809f7168a4db1ffa2a9e0fdfa70a5cee4d` ; ce n'est pas un digest de registre.
Construite hors réseau avec `web/dubbing/Dockerfile.direct-stream`, depuis la
base immuable déjà utilisée `sha256:616daff6857e4d9dc52f83dcc2deb7bd97cc6fbf96968ff4d719b9b6d8a53c3e`.
Seule la limite `MAX_VOICE` de l'image passe de 256 à 768 Mio ; l'encodage et
le graphe de rendu sont inchangés.

Dans un conteneur sans réseau, racine RO, 2 CPU/1 Gio, les trois tests passent :
rendu court et vérification audiovisuelle synthétique, refus de manifestes
incorrects, limite de taille (fichier creux à 768 Mio et refus à 768 Mio + 1).
La limite n'a pas été éprouvée avec 768 Mio d'octets réels ni via le courtier.

Le worker garde les plafonds 256 Mio pour le VAD et le rendu ; ils doivent être
adaptés uniquement avec les profils, quotas et tests de bout en bout associés.
Le producteur final FIFO peut émettre un FLAC sans durée de format déclarée ;
le rendu actuel exige `format.duration` et peut donc le refuser. Ce point reste
à tester puis corriger sans modifier le graphe d'encodage avant intégration.

Un VAD continu est faisable en décodant FFmpeg vers un pipe PCM en trames de
30 ms et en maintenant un seul état WebRTC. Cela évite les fenêtres et leurs
frontières ; la sortie des régions doit être bornée et vérifiée avant ACK.
Le code de référence `speech.analyze_wav` utilise déjà des trames de 30 ms,
mais lit un WAV et accumule les indicateurs avant de les fusionner : ce n'est
pas un profil FLAC continu qualifié. Le profil VAD administrateur installé
n'est pas dans ce dépôt ; son comportement mémoire et ses limites réelles ne
sont pas établis ici. Une image VAD spécifique, l'essai 2 h et les mesures de
RAM, durée, limites, reprise et sortie restent à réaliser. Aucun courtier ni
service public n'a été utilisé pour ces tests.

## Mise à jour du 4 novembre : courtier de qualification

L'administrateur a installé `tarjama-tts-vad-long-test-v1` et qualifié 7199 s
de silence ainsi que les régressions courtes. Le client candidat utilise ce
profil, avec la limite de 768 Mio. Le vrai courtier a ensuite exécuté les trois
tests applicatifs VAD (FLAC seekable, FLAC écrit en flux, silence), y compris
checkpoint, ACK perdu et reprise : PASS sur PostgreSQL isolé. Cela ne valide
pas une conférence réelle ni le parcours long complet.

Le rendu direct accepte maintenant la même taille et décode en flux avec
FFmpeg lorsque le FLAC ne fournit pas `format.duration`, sans changer le graphe
ni le codec. Image Docker locale corrigée :
`sha256:00d93e901646919e9ef7a8b8ca5d4c37f743d908164df7b5e4b03aa1abba466e`.
Quatre tests conteneur hors réseau réussissent, dont un FLAC effectivement écrit
par pipe sans durée et le rendu synthétique avec sous-titres. L'administrateur
a installé l'image sur le profil de qualification ; pas d'activation publique.

Le candidat `brokerDirectRenderer` peut explicitement utiliser les fenêtres
source, les checkpoints de prises, la composition TAR, le handoff FLAC RO, le
VAD vocal continu, S1 puis le rendu 8 Gio. Ce choix exige une construction
explicite avec `AudioDeliveryRoot`, il n'est pas activé par le worker public.
Les plafonds du contrôle de reçu et de publication sont relevés à 8 Gio. Les
tests isolés de reprise et d'annulation passent. L'administrateur a exécuté
le trajet complet ci-dessus dans le pod restricted avec `/delivery` RO,
PostgreSQL éphémère et mTLS : `PASS_RESTRICTED_LONG_WORKER_POD`. L'essai
porte sur la fixture synthétique courte, pas sur une conférence longue réelle.

### Essai réussi en pod de qualification

Image locale de test `tarjama-dubbing-tests:long-worker-final-20261104`, ID
`sha256:0b2750b18e8566038fd5390a734d53a3b4a90d41a6fd2fc5bfcc85b6f238c9cb`
(ID local, pas digest de registre). Reprendre le pod restricted antérieurement
qualifié, PostgreSQL sidecar loopback, identité mTLS de test renouvelée, relais
limité et PV de remise privé en lecture seule sur `/delivery`. Fixture source
MP4 synthétique `dubbing-audio-chain-synthetic-20261104.mp4`, SHA
`e526c9dfae9551a6d4bb9a3544d8b2b3ae10baa9e9ffdac3c9a4bcfbf2d31701` ;
aucun média utilisateur. Conserver `/journal` et les diagnostics si l'essai
échoue avant toute opération ACK ou nettoyage supplémentaire.

Commande : `/test -test.run=^TestSourceComposeVADLiveSynthetic$ -test.count=1 -test.timeout=9m -test.v`.
Variables : `TARJAMA_AUDIO_CHAIN_LIVE=1`, `TARJAMA_AUDIO_CHAIN_RENDER=1`,
`TARJAMA_AUDIO_CHAIN_PUBLICATION=1`, `TARJAMA_AUDIO_CHAIN_POD=1`,
`TARJAMA_AUDIO_CHAIN_WINDOWS=1`, `TARJAMA_AUDIO_CHAIN_LONG_RENDER=1`,
`TARJAMA_AUDIO_CHAIN_FIXTURES=/fixture`, `TARJAMA_AUDIO_CHAIN_JOURNAL=/journal`,
`SUBTITLE_LAYOUT_SCRIPT=/layout/main.py`, et `TEST_DATABASE_URL` par secret
de test. Les prises sont synthétiques ; aucun appel IA ne sera effectué. Le
test vérifie l'accès au premier export, interrompt synthétiquement après le
commit du second avant ACK, réconcilie puis télécharge le résultat. Le PV et
son autorisation réseau nécessitent toujours l'installation administrateur
isolée ; l'essai ne prouve ni le rendu d'une conférence de deux heures ni la
qualité des voix ou la reprise après crash du nœud.
Après succès, le test programme et réconcilie la suppression de la remise FLAC
intermédiaire ; après échec, conserver le journal et diagnostiquer avant ACK.

## Bilan et conditions avant release

`PASS_RESTRICTED_LONG_WORKER_POD` a été rapporté par l'administrateur pour
l'image ci-dessus : vrai courtier, PV RO, mTLS et base éphémère. L'essai
utilise un extrait synthétique court ; il ne valide pas les performances ni la
qualité de conférences longues.

Les comparaisons des trois voix sur de courts passages, avec la voix 4482
retenue par le propriétaire, sont dans
`web/review/tts-qualification-20261101/README.md`. Elles ne constituent pas une
évaluation perceptive complète. Avant ouverture du doublage, qualifier sur
une vraie conférence représentative l'intelligibilité, la synchronisation,
les transitions, les vitesses de la vidéo, les ressources et temps réels,
l'annulation et la reprise après perte de worker et de nœud. Les attributions
CC BY des voix doivent être accessibles aux utilisateurs.

Les profils et volumes ici sont des ressources de qualification ; le worker
public reste désactivé. Une réponse mTLS 401/403 pendant rotation de l'identité
nécessite une reprise explicitement qualifiée. Un commit candidat n'autorise ni
activation ni levée de ces prérequis.
