# VAD et plan de rendu longs — candidats hors production

## Reprise de la remise

L'administrateur a qualifié dans un pod `restricted` l'image
`sha256:881988aed8ad2e68af62e4361069d71f8dcc756d8debcfb81fa68ddc2c01a0f8` :
TAR, remise FLAC RO, ACK perdu, SIGKILL du worker et reprise sur PostgreSQL
sidecar. Namespace et PV de test ont été retirés, identité tournée ; atelier
inchangé. Ce succès ne qualifie pas une panne du courtier ni un média long réel.

## Fenêtres VAD source

`planLongVADWindows` crée des cœurs consécutifs de 57 s et ajoute jusqu'à
1,5 s de contexte de chaque côté ; les fenêtres restent au plus à 60 s.
`prepareLongSourceVAD` les soumet séquentiellement aux profils source et VAD
de qualification existants. Leurs checkpoints sont conservés avant ACK et
rejoués. Les régions validées sont reportées en temps absolu puis coupées à
leur cœur ; seules les régions exactement jointives sont fusionnées. On ne
remplit pas artificiellement une pause. La durée d'entrée est limitée à 2 h.

Tests Go : passage d'une frontière, pause conservée, refus de trous et de
régions incohérentes, limites à deux heures. Le vrai courtier a aussi testé
la fonction sur la fixture synthétique de 6 s et son rejeu (une seule fenêtre).
Une comparaison locale de 120 s, construite en répétant un extrait TTS
synthétique autour des frontières, a donné 18 régions en continu et 18 en
fenêtres, sans écart détecté à une résolution de 30 ms. Ce n'est qu'une fixture :
WebRTC est sensible à son état, et le chevauchement ne garantit pas l'égalité
sur une conférence réelle, notamment avec des mots courts aux frontières.

## Fenêtres de la voix française scellée

Le profil local candidat `voice_window_profile.py` a une image distincte :
`tarjama-voice-window:qualification-20261104`, ID Docker local
`sha256:efde9d4af97fcbf777897695bdf0c3a91e1fca02c1ba06dc96e7e2c04b546939`
(pas un digest de registre). Entrypoint fixe `/usr/bin/python3 -B
/app/voice-window/voice_window_profile.py`.

Le courtier fournirait uniquement `/inputs/voice.flac` et
`/inputs/manifest.json` (2048 octets max). Le manifeste est un objet strict :

```json
{"version":1,"source":{"size":12345,"sha256":"<64-hex>"},
 "source_samples":6240000,"start_sample":3072000,"window_samples":96000}
```

La source est mono FLAC 48 kHz, au plus 768 Mio et 345 600 000 échantillons ;
début et longueur sont des multiples de 48 échantillons, et la fenêtre est
positive, dans la source et au plus 2 880 000 échantillons. Le courtier doit
lier la taille et l'empreinte du manifeste au **reçu de remise déjà vérifié**
et monter le même inode effectivement scellé. Le producteur vérifie taille et
stabilité de l'inode mais ne relit pas 768 Mio pour calculer le SHA à chaque
fenêtre ; le montage RO seul ne garantit pas cette identité.

Sorties fixes `window.flac` (16 Mio maximum) et `window-info.json` (objet
version 1 contenant SHA du manifeste, SHA/taille source, échantillons source,
début, échantillons, SHA/taille fenêtre). Le producteur décode la fenêtre avant
de confirmer son nombre exact d'échantillons. Il laisse une sortie partielle
sans reçu en cas d'échec ; le courtier doit la rejeter et nettoyer avant ACK.
Pas de chemin ni commande fournis par le client. Prévoir 2 CPU, 1 Gio, durée
et processus bornés, racine RO, réseau coupé et réservation physique du
résultat, sous les protections du courtier de qualification.

Tests locaux et image : un FLAC synthétique de 130 s, écrit initialement en
flux sans table de recherche, a été décodé en continu puis comparé aux fenêtres
0–2, 64–66 et 128–130 s : 96 000 échantillons identiques pour chacune. Les
bornes, début non aligné, lien symbolique et sortie sans reçu en cas de refus
sont testés. Un essai indépendant a mesuré les trois seeks à environ 0,12–0,15 s.
Ces mesures ne garantissent ni la précision sur tous les FLAC réels, ni le coût
d'une fenêtre proche de la fin d'une piste de 2 h. Le profil n'est ni installé,
ni appelé par le worker et doit être qualifié avec le courtier et son contrat
de montage scellé avant emploi.

Le calcul applicatif `prepareLongVoiceVAD` prépare désormais les fenêtres,
valide l'empreinte de chaque extrait et son résultat VAD, puis fusionne les
cœurs en conservant les silences. Tests hors réseau : frontières, silence,
erreur d'identité et annulation. L'extraction reste une interface candidate :
le raccordement réel doit lier la source au reçu FLAC, vérifier et enregistrer
les sorties avant ACK et reprendre les checkpoints. Aucun montage scellé ni
worker long n'est encore branché par cette fonction seule.

### Interfaces nécessaires en qualification

* Fenêtre vocale : création idempotente liée à l'identifiant distant du
  handoff FLAC déjà validé ; le courtier monte le même inode scellé en entrée
  fixe, vérifie taille et SHA auprès du reçu, accepte le manifeste ci-dessus
  et retourne les empreintes des deux sorties fixes. L'accès doit rester borné
  au propriétaire et au travail associés, sans chemin fourni par le client.
* Rendu direct : liaison analogue à la source vidéo épinglée **et** au handoff
  FLAC scellé de 768 Mio au maximum, plus `manifest.json` et `subtitles.ass`
  bornés ; aucun téléversement intégral de la piste à chaque tentative. La
  définition idempotente doit inclure les identités et empreintes des deux
  entrées, et le reçu du MP4 doit rester stable jusqu'au commit et à l'ACK.
  Prévoir explicitement une limite de sortie qualifiée adaptée, sans confondre
  taille du MP4 et RAM, et une réservation physique avant admission.
* Pour les deux profils : états et réponses précis pour annulation et reprise,
  accès après rotation mTLS, et nettoyage idempotent après ACK ou annulation.
  En cas de dépassement de quota ou d'entrée remplacée : échec sans publication.

Un second essai local utilise le profil candidat sur une piste synthétique de
7200 s écrite en FLAC par flux sans réécriture de l'en-tête, principalement silencieuse, avec des
marqueurs de bruit de deux secondes à 0, 3600 et 7198 s. Les trois fenêtres sont
identiques à leurs marqueurs (96 000 échantillons chacune), en 0,354 s,
0,333 s et 0,335 s ; le FLAC fait seulement 1 567 733 octets. Cette fixture très
compressible ne représente pas une vraie conférence ni une source de 768 Mio.

## Plan et publication

`planLongDirect` assemble un plan temporel à partir des checkpoints de prises
et du VAD source vérifiés, avec plafond de 2 h **après adaptation**.
`finaliseLongDirect` exige le VAD correspondant à l'empreinte de la piste
finale et réutilise S1 et les règles d'atténuation du chemin court. Tests
synthétiques : plan, identité du VAD, alignement, S1 et refus d'une activité
absente ou désordonnée. Ces fonctions ne soumettent pas de rendu et ne sont
pas raccordées au worker public.

Blocage concret : le profil de rendu direct disponible accepte la piste vocale
comme upload limité à 256 Mio. Une remise FLAC scellée peut atteindre 768 Mio.
Avant de parler de publication longue, qualifier un contrat administrateur
qui lie sans chemin libre ce handoff audio au rendu, ou une autre remise bornée,
et assembler le VAD voix par fenêtres. Le commit vidéo existant doit toujours
revérifier projet, génération et bail, après contrôle du résultat, avant ACK.
Temps et mémoire réels, frontières VAD et évaluation audiovisuelle sur
conférence restent ouverts. Aucun déploiement.

## Panne du courtier et identité de qualification

L'administrateur a arrêté brutalement le seul courtier de test pendant une
écriture synthétique de deux heures : le flux incomplet a échoué sans remise
publiée ; après redémarrage et rotation de l'identité, une nouvelle tentative
TAR a réussi. Ce résultat ne démontre pas encore la reprise d'un worker réel
connecté pendant ce redémarrage.

Le worker candidat conserve maintenant le travail et son bail lorsqu'un
fournisseur signale une erreur temporaire. Un test PostgreSQL isolé vérifie
qu'aucun checkpoint partiel n'est enregistré et qu'après expiration du bail
une reprise enregistre exactement une unité. Une fabrique facultative de
qualification peut recréer le client et ses adaptateurs à chaque unité ; le
lecteur d'identité relit les fichiers mTLS et le jeton. Un test TLS local
vérifie que l'ancienne identité est refusée et que la nouvelle fonctionne.
Cette fabrique n'est pas raccordée à la production. Une réponse 401/403 après
rotation en cours d'unité reste classée comme refus permanent : la détection
fiable de rotation et la reprise réelle correspondante restent à qualifier.

Pour poursuivre la qualification longue, il faut en particulier le profil
fenêtre audio ci-dessus monté sur la remise FLAC scellée, puis un rendu direct
capable d'utiliser cette même remise sans téléversement limité à 256 Mio.
L'administrateur a confirmé sur le courtier de test que l'annulation pré-ACK
est répétable et empêche une remise tardive (409, GET 404). Le worker candidat
persiste l'intention, envoie la tombe, persiste son résultat puis réconcilie
l'ACK séparément. Le test PostgreSQL simule une réponse perdue et vérifie la
reprise ; la panne du courtier entre tombe et unlink reste à qualifier par
l'administrateur. Les essais existants ne valident ni une conférence réelle
longue ni un crash du nœud.
