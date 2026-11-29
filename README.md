# Brief Studio

Brief Studio génère des briefs en français sur les futures NQ et ES avec ChatGPT, Claude ou Gemini. La version web locale fonctionne depuis un navigateur sur macOS et Windows. Chaque brief peut aussi être exporté en HTML autonome pour la lecture hors ligne.

[Télécharger la dernière version stable](https://github.com/vbmm/brief-studio/releases/latest) · [Voir toutes les versions](https://github.com/vbmm/brief-studio/releases) · [Licence MIT](LICENSE)

## Lancer la version web locale

Les ZIP Mac ciblent macOS 12 Monterey et les versions ultérieures. Choisis ARM64 sur Apple Silicon et x64 sur Mac Intel.

1. Décompresse le ZIP correspondant à ton système et à ton processeur. Sur Windows, ouvre **Brief-Studio-Web.exe**. Sur Mac, ouvre **Ouvrir-Brief-Studio.command**.
2. Garde la fenêtre de lancement ouverte. Ton navigateur affiche Brief Studio. Si besoin, ouvre l’adresse indiquée dans la fenêtre de lancement.
3. En séance, ouvre **Nouveau brief** et choisis un fournisseur déjà configuré ou **Copier-coller · sans clé API**.

Au premier lancement, **Bien démarrer** s’ouvre automatiquement. Choisis **Créer mon premier brief** pour démarrer. Le guide est marqué comme terminé une fois le brief enregistré. Tu peux aussi choisir **Terminer le guide** directement, ou **Plus tard** pour le retrouver au prochain lancement. **Voir un exemple** ouvre une édition fictive. Retrouve le guide et ses instructions sur les sources, les connexions et la planification depuis la bibliothèque. Ensuite, Brief Studio ouvre le dernier brief et la recherche de la bibliothèque permet de retrouver les précédents.

Après un premier brief en séance, **Générer le brief** reprend le mode de rédaction, le modèle et le GEX du dernier brief que tu as lancé et enregistré. **Modifier** ouvre le formulaire avec ces réglages. La note et le lien restent propres à chaque édition. Avec Claude ou Gemini sans clé, le raccourci **Préparer le prompt** ouvre le parcours de copier-coller.

Pendant une fermeture identifiée des futures NQ et ES, **Nouveau brief** propose **Générer la synthèse**. La synthèse factuelle date les dernières cotations vérifiées, indique la référence RTH disponible et s’exporte en HTML. Elle est calculée localement à partir des données publiques et des notes saisies. La 0.3.8 reconnaît les fermetures régulières et le créneau Thanksgiving vérifié du 26 novembre 2026. Durant les autres horaires spéciaux et en séance, le contrôle de fraîcheur habituel s’applique.

Les paquets web intègrent le serveur, le lecteur et le moteur. Leur lancement ne demande ni Go, ni Python, ni Codex. La connexion et la génération nécessitent Internet. Le serveur écoute sur `127.0.0.1` uniquement. Les briefs restent dans `%LOCALAPPDATA%\Brief Studio Web\briefs` sur Windows et `~/Library/Application Support/Brief Studio Web/briefs` sur Mac. Utilise **Exporter en HTML** pour obtenir un fichier lisible sur un autre ordinateur.

### Choisir un fournisseur IA

- **ChatGPT** utilise **Continuer avec ChatGPT** dans le même onglet. Le panneau indique si la session est mémorisée, temporaire ou à renouveler. Si le coffre existe et que l’enregistrement a échoué, **Ressayer la sauvegarde** réessaie pour la session en cours. [Connexion avec ChatGPT](https://developers.openai.com/siwc/token-sharing-open-source)
- **Claude** utilise une clé API Claude Console, créée dans l’espace de travail qui donne accès aux modèles souhaités. L’usage est facturé par Anthropic selon la configuration de cet espace. [Clés Claude Console](https://platform.claude.com/settings/keys) · [Authentification Claude](https://platform.claude.com/docs/en/manage-claude/authentication)
- **Gemini** utilise une clé API Google AI Studio. Les quotas et la facturation dépendent du projet de la clé. [Clés Google AI Studio](https://aistudio.google.com/apikey) · [Utiliser les clés Gemini](https://aistudio.google.com/docs/api-key)

Brief Studio vérifie l’accès au catalogue du fournisseur avant d’enregistrer la clé. La session ChatGPT et les clés API sont conservées séparément dans le Trousseau macOS ou protégées par DPAPI sous Windows. Le panneau permet de retirer chaque connexion. Sur Mac, une version signée ad hoc utilise ses propres entrées de Trousseau et peut demander de configurer les comptes à nouveau. En séance, les observations résumées, la note et les extraits de sources retenus sont transmis au fournisseur choisi.

### Utiliser Claude ou Gemini sans clé API

1. Dans **Nouveau brief**, sélectionne **Copier-coller · sans clé API** et prépare le prompt. Il contient les instructions et les données NQ/ES collectées par l’app.
2. Relis le prompt. Si tu as saisi une note ou activé des sources personnelles, des extraits et niveaux retenus peuvent y figurer. Copie le prompt dans une nouvelle conversation sur Claude ou Gemini.
3. Copie la réponse JSON du chat et colle-la dans Brief Studio. L’app vérifie la référence du prompt et les champs NQ/ES, puis compose le brief et l’ajoute à la bibliothèque avec l’export HTML habituel.

Garde l’onglet Brief Studio ouvert pendant l’aller-retour dans le chat. Si tu fermes le composeur, **Reprendre le brief** retrouve le prompt et la réponse déjà saisie dans cet onglet, jusqu’à l’expiration indiquée. Après expiration, prépare un prompt avec de nouvelles observations. Si la séance a fermé, choisis la synthèse de marché fermé. La planification utilise une connexion ChatGPT ou une clé API. [Skills dans Claude](https://support.claude.com/en/articles/12512180-use-skills-in-claude) · [Gems dans Gemini](https://support.google.com/gemini/answer/15146780)

### Planifier un brief

Ouvre **Planification** après avoir configuré ton fournisseur. Choisis l’heure, le fuseau, les jours, le fournisseur, le modèle et le mode GEX. Autorise l’utilisation automatique de ce compte ou de cette clé et des sources actives, puis clique sur **Enregistrer et activer**. La planification est désactivée au premier lancement. **Mettre en pause** suspend les prochains départs. Après la déconnexion du compte choisi ou le remplacement de sa clé, confirme à nouveau la planification. [Conditions de connexion ChatGPT](https://openai.com/policies/sign-in-with-chatgpt-terms/)

Laisse le lanceur ouvert et l’ordinateur éveillé à l’heure choisie. Le navigateur peut être fermé. Le dernier résultat et le prochain départ sont affichés dans **Planification**. Les briefs sont enregistrés dans la bibliothèque de l’app. Les créneaux passés de plus de cinq minutes sont ignorés. Le modèle doit rester disponible sur ton compte.

### Contexte du brief et historique

**L’essentiel** regroupe en tête de la gazette les repères datés de NQ et ES et les échéances du calendrier disponibles. **Lire le brief complet** donne accès à l’analyse et aux sources.

Le brief de base recueille les cotations différées et les dernières séances RTH achevées pour NQ et ES, les communiqués de la Fed et le calendrier économique US des 14 prochains jours à New York. Il ajoute les dernières observations datées disponibles pour le VIX, le dollar, le rendement US à 10 ans, le pétrole et l’or. Quand le BLS publie des données récentes dont l’heure et la période sont vérifiables, le brief affiche les chiffres mensuels d’inflation et d’emploi. Le calendrier garde son rôle de rappel d’horaire. [BLS calendrier](https://www.bls.gov/help/hlpiCAL.htm) · [BLS inflation](https://www.bls.gov/news.release/cpi.nr0.htm) · [BLS emploi](https://www.bls.gov/news.release/empsit.nr0.htm) · [Fed](https://www.federalreserve.gov/newsevents/calendar.htm)

Chaque nouveau brief conserve un instantané local versionné de ses sources et observations, avec leurs dates et le moment de la collecte. Les chiffres retenus du brief précédent peuvent servir de comparaison dans une section distincte. **Bien démarrer** montre les derniers instantanés. Le modèle ou le chat choisi reçoit les extraits retenus dans le prompt. L’export HTML contient le brief et les références affichées. Le profil local conserve le contexte détaillé et les connexions.

### Utiliser ses propres données GEX et niveaux futures

Dans **Nouveau brief**, choisis le mode adapté au relevé disponible.

- **Sans GEX**, le mode par défaut. Le brief ignore le gamma. Les niveaux récents de profil ou VWAP restent utilisables.
- **Afficher le GEX public**. Brief Studio interroge l’API publique de FlashAlpha pour les options sur les futures CME NQ et ES. Le relevé différé s’affiche localement s’il est disponible. En cas d’indisponibilité, le brief est généré et le panneau indique l’absence du relevé. Ouvre **Sources → Tester le GEX public** pour vérifier la couverture. [Documentation FlashAlpha](https://flashalpha.com/docs/api-specification) · [Conditions FlashAlpha](https://flashalpha.com/terms)
- **Avec GEX importé**. Un relevé gamma récent pour au moins un contrat est requis. Tu peux importer NQ, ES ou les deux. Le brief indique la couverture de chaque contrat. Le signe du gamma sert de contexte et ne valide pas une direction à lui seul.

Dans **Sources → Niveaux et GEX**, télécharge le modèle JSON si tu utilises tes propres données. Renseigne les valeurs de ton outil et importe le fichier.

Le format `brief-studio/market-input/v1` exige le nom de l’outil (`source`), l’heure réelle d’observation (`observedAt` en RFC 3339) et un objet `instruments` avec une ou deux clés `NQ` et `ES`. Chaque entrée contient le symbole correspondant `NQ=F` ou `ES=F` et au moins un objet `gamma` ou `levels`. Les champs d’un objet sont facultatifs, avec au moins une valeur renseignée.

| Objet | Champs |
| --- | --- |
| `gamma` | `regime` (`positive`, `negative`, `neutral`), `flip`, `callWall`, `putWall` |
| `levels` | `poc`, `val`, `vah`, `vwap` |

Exprime les niveaux en points du future correspondant à la série utilisée par Brief Studio. Ton outil doit assurer la correspondance de l’échéance et la conversion éventuelle depuis un indice ou un ETF avant export. La fenêtre de fraîcheur est de 24 heures. La date du modèle JSON est volontairement ancienne. Renseigne l’heure réelle du relevé. Si le fichier combine plusieurs observations, indique la plus ancienne d’entre elles.

L’import remplace le dernier instantané de ce profil. Un outil local peut aussi produire le même JSON et remplacer `market-input.json` dans le dossier indiqué par `--data-dir`. Écris d’abord dans un fichier temporaire du même dossier, puis remplace le fichier en une opération. Brief Studio relit le fichier à chaque génération.

Les champs retenus de ton fichier sont ajoutés au contexte envoyé au fournisseur IA choisi. Le nom de l’outil et l’heure restent affichés dans le brief et son export HTML. Le champ facultatif `sourceURL` ajoute un lien HTTPS de référence sans déclencher de requête de l’app. Laisse les clés et jetons dans ton outil.

### Connecter ses sources personnelles

Les cotations NQ/ES, le calendrier économique et les actualités publiques sont inclus. Ouvre **Sources** pour ajouter les analyses de Stoic ou les titres de Walter. Sur chaque connecteur, **Enregistrer** mémorise la configuration et **Tester** indique combien de résultats récents sont accessibles. En séance, Brief Studio consulte les sources configurées à la préparation de chaque brief, y compris pour les briefs planifiés. Brief Studio ne lance pas de collecte en continu.

**Utiliser public analysis** remplit le salon Stoic et **Ajouter @Deitaone** complète la liste des comptes X. Clique sur **Enregistrer** pour appliquer le changement, puis sur **Tester** si tu veux vérifier le connecteur.

#### Discord · Analyses Stoic

1. Rejoins **The Stoictraders**. L’invitation t’amène au salon **verify**. Termine la vérification Discord, puis ouvre **public analysis**. Le lien du salon est le même pour tous les membres qui y ont accès. [Rejoindre Stoic](https://discord.gg/the-stoictraders-1104484460981928038) · [Ouvrir public analysis](https://discord.com/channels/1104484460981928038/1288147789565661309)
2. **Pour lire le salon automatiquement**, demande à un administrateur de Stoic d’ajouter un bot qui dispose des permissions **Voir le salon** et **Voir les anciens messages** sur **public analysis**. Le responsable du bot trouve son jeton dans **Bot**, dans le portail développeur Discord. Pour lire le texte des messages, il active **Message Content Intent** si Discord lui accorde cet accès. [Portail Discord](https://discord.com/developers/applications) · [Permissions de lecture](https://docs.discord.com/developers/resources/message#get-channel-messages) · [Accès au contenu des messages](https://docs.discord.com/developers/events/gateway#message-content-intent)
3. Dans **Sources → Discord → Connecter un bot Discord**, colle le lien **Ouvrir public analysis** dans **Salon Discord**. Tu peux aussi utiliser l’identifiant du salon (`1288147789565661309`) ou copier le lien d’un message du salon. Renseigne **Jeton du bot Discord**, puis clique sur **Enregistrer → Tester**. Garde le jeton de ton compte Discord et tes cookies de session dans Discord. [Copier un lien dans Discord](https://support.discord.com/hc/en-us/articles/206346498-Where-can-I-find-my-User-Server-Message-ID) · [Règle Discord sur les comptes automatisés](https://support.discord.com/hc/en-us/articles/115002192352-Automated-User-Accounts-Self-Bots)
4. **Si aucun bot n’a accès au salon**, ajoute un court extrait que tu es autorisé à partager dans **Nouveau brief → Options du brief → Contexte macro**, puis colle le permalien dans **Lien de la source**. Pour ajouter plusieurs messages, importe un relevé JSON dans **Sources → Discord**.

Pour créer le relevé Discord, clique sur **Télécharger le modèle** dans **Sources → Discord**. Indique l’heure réelle de collecte dans `observedAt`. Dans `messages`, ajoute jusqu’à 20 objets avec le permalien du message `url`, sa date de publication `publishedAt` et un court extrait `text`. Utilise des dates avec fuseau horaire au format RFC 3339 et un fichier de 16 Kio maximum. Clique sur **Importer un fichier Discord**. L’app utilise les messages et relevés des 36 dernières heures. Le convertisseur accepte les captures JSONL d’un collecteur autorisé et garde les messages récents avec un permalien et une date de collecte cohérente.

```sh
python3 tools/export-discord-snapshot.py --input captures-discord.jsonl --output discord-snapshot.json
```

#### X · Titres de Walter Bloomberg (@deitaone)

- **API X · Mac et Windows.** Ouvre ton application dans la **console développeur X**, puis **Keys and tokens** pour obtenir son jeton **Bearer**. L’application doit avoir accès à **Recent Search**. Dans **Sources → X → Connecter l’API X**, saisis `@deitaone` dans **Comptes X**. Tu peux ajouter jusqu’à quatre autres comptes publics, séparés par des virgules. Colle le jeton dans **Bearer Token de l’application X**, puis clique sur **Enregistrer → Tester**. L’app demande jusqu’à 25 publications par recherche et retient celles des 36 dernières heures. X peut facturer le test et la collecte du brief. [Console développeur X](https://developer.x.com/en/portal/dashboard) · [Recherche récente](https://docs.x.com/x-api/posts/search/quickstart/recent-search) · [Tarification](https://docs.x.com/x-api/getting-started/pricing)
- **Bird · Mac.** Si `bird` est déjà installé et configuré sur ton Mac, connecte-toi à X dans le profil Chrome que Bird utilise. Dans **Sources → X**, clique sur **Actualiser Walter avec Bird** avant de créer le brief. Ce bouton récupère un lot de posts publics récents de `@deitaone` et l’enregistre dans un fichier local. Réutilise le bouton pour actualiser ce fichier. Le projet Bird d’origine est déprécié. Pour une nouvelle configuration, utilise l’API X ou l’import. [Projet Bird d’origine](https://www.npmjs.com/package/@steipete/bird)
- **Fichier JSON · Mac et Windows.** **Sources → X → Importer un fichier X** accepte un instantané local avec les identifiants publics, les comptes, les dates et des extraits courts facultatifs. Le convertisseur Python peut lire la base et l’état du collecteur historique. Avec `--bird-stdin`, il peut aussi lire une capture publique Bird. L’option `--include-excerpts` ajoute les extraits. Si ton collecteur est déjà planifié, il peut remplacer `x-snapshot.json` en une opération dans le profil local de Brief Studio. L’app relit le fichier à chaque préparation de brief en séance.

Pour préparer ce JSON à la main, indique `schema` avec la valeur `brief-studio/x-snapshot/v1`, l’heure de collecte dans `observedAt` et jusqu’à 25 publications dans le tableau `posts`. Pour chaque publication, renseigne `id` avec le numéro après `/status/` en chaîne de caractères, `account` avec le nom du compte sans `@` et `publishedAt` avec sa date de publication. Le champ `text` peut contenir un extrait. Utilise des dates RFC 3339 avec fuseau horaire.

```sh
python3 tools/export-x-snapshot.py --database /chemin/market-posts.db \
  --health /chemin/health.json --accounts deitaone --include-excerpts --output x-snapshot.json
```

#### Fraîcheur, stockage et partage

Pour Discord et X, un fichier local reste prioritaire sur le connecteur en ligne, même après 36 heures. **Sources** indique son état. Actualise le fichier, ou clique sur **Retirer le fichier Discord** ou **Retirer le fichier X** pour réutiliser le connecteur en ligne et son bouton **Tester**.

Coche **Garder le jeton sur cet ordinateur** pour retrouver la connexion au prochain lancement. L’app enregistre le jeton dans le Trousseau macOS ou le protège par DPAPI sur Windows. Sans cette option, le jeton reste disponible jusqu’à l’arrêt du lanceur. **Déconnecter** efface la configuration et le jeton de ce connecteur. Les anciens jetons enregistrés en clair sont migrés quand le coffre peut les stocker et les relire. Vérifie le statut dans **Sources**.

Les jetons authentifient uniquement les requêtes vers Discord ou X. Les extraits retenus peuvent être transmis au fournisseur IA choisi ou apparaître dans le prompt à copier. Le brief et l’export HTML peuvent contenir les références des messages ou publications. Avant de générer ou de partager un export, vérifie que les extraits et les liens peuvent être partagés avec leurs destinataires.

Pour lancer depuis le code source avec Go 1.23 ou ultérieur, exécute `go run ./web`. L’option `--no-browser` affiche uniquement l’adresse et `--data-dir` permet de choisir le dossier de stockage. `go test ./...` vérifie le moteur et le serveur. Sur Mac, `packaging/build-web.sh` utilise Go 1.23.x à 1.26.x pour construire les ZIP macOS et Windows x64 et ARM64 et leurs sommes SHA-256 dans `dist/web-<version>/`. Le script vérifie la cible macOS 12 dans les deux binaires Mac. Les ZIP macOS utilisent une signature ad hoc. Si macOS bloque l’exécutable téléchargé, tu peux utiliser le lancement depuis le code source.

### Mettre Brief Studio à jour

À partir de la 0.5.1, les ZIP Mac et Windows vérifient au démarrage puis toutes les six heures d’ouverture si une version stable compatible est publiée dans [Brief Studio sur GitHub](https://github.com/vbmm/brief-studio/releases). L’app prépare le ZIP correspondant à ton système et à ton processeur, après vérification de son empreinte SHA-256 fournie par GitHub. Quand **Mise à jour prête** apparaît, ferme et rouvre le même lanceur. Tes briefs, sources et réglages restent dans ton profil. Sur Mac, la signature ad hoc peut demander de reconnecter tes comptes.

Après une mise à jour, **Nouveautés** présente les changements de la version installée. Tu peux consulter ces notes à nouveau dans **Mises à jour**. Ce panneau permet aussi de désactiver les téléchargements automatiques, de vérifier manuellement ou d’ouvrir GitHub. Le lancement depuis le code source et les profils personnalisés sous Windows utilisent la vérification manuelle. Pour récupérer la version du ZIP d’origine lors d’un démarrage de dépannage, lance l’exécutable avec `--skip-updates`.

Si tu utilises la 0.4.0 ou la 0.5.0, télécharge et décompresse une fois le ZIP d’une version avec les mises à jour automatiques. Lance dorénavant ce ZIP décompressé.

## Lancer l’app native historique sur Mac

1. Ouvre **Brief Studio.app** et sélectionne **Exemple NQ / ES** pour voir la présentation.
2. Choisis **Nouveau brief**, puis **Continuer avec ChatGPT**. Le navigateur gère la connexion. Quand le compte autorise l’utilisation du forfait, choisis un modèle et lance **Générer**.
3. Sélectionne **Partager → Exporter pour Windows et navigateur**. Envoie le fichier HTML. Il se lit d’un double-clic et se suffit à lui-même.

Si aucun onglet ne s’ouvre, **Copier le lien** dans la fenêtre de connexion permet de coller la demande directement dans la barre d’adresse. Le lien expire au bout de trois minutes. Chaque nouveau build d’essai signé ad hoc peut demander une nouvelle connexion.

Le lecteur `viewer/index.html` accepte également un brief JSON ou Markdown local. Le fichier `Exemple-brief-NQ-ES.html` produit par le build contient des données fictives et peut servir de démonstration.

L’app native collecte les cotations futures différées de Yahoo Finance et les titres monétaires de la Fed. Elle permet de joindre une note macro et un lien. Les connecteurs personnels et le calendrier économique se configurent dans la version web. [Sources Fed](https://www.federalreserve.gov/feeds/feeds.htm)

## Données et compte dans l’app native

La connexion suit le parcours OpenAI destiné aux apps locales open source. Les autorisations et la session sont conservées dans le Trousseau de ce Mac. Quand tu cliques sur **Générer**, l’app transmet à OpenAI les observations résumées et la note saisie. Ton espace de travail et ton forfait déterminent l’accès et les limites. La bibliothèque est locale dans `~/Library/Application Support/Brief Studio/Briefs`. Un export comprend le contenu du brief et ses sources, y compris la note facultative. L’app permet de déconnecter le compte. Tu peux aussi révoquer l’accès depuis ChatGPT. [Connexion avec ChatGPT](https://developers.openai.com/siwc/token-sharing-open-source) · [Gérer l’utilisation](https://chatgpt.com/settings/usage)

## Préparer une distribution de l’app native

`swift test` exécute la suite. `packaging/build.sh` crée l’application, le ZIP, sa somme SHA-256 et les deux HTML. Le paquet vise macOS 14 ou plus récent. `BRIEF_UNIVERSAL=1` compile pour Apple Silicon et Intel. Le paquet local utilise une signature ad hoc. Pour la distribution normale, utilise un certificat Developer ID et la notarisation Apple.

Les builds utilisent `vbmm/brief-studio` pour les mises à jour. Un fork peut changer `BRIEF_RELEASE_REPOSITORY` au build. La version est lue dans `BRIEF_VERSION` au format `1.2.3`. L’app consulte GitHub Releases et ouvre la page de téléchargement si une version plus récente existe. L’utilisateur installe cette version. [API GitHub Releases](https://docs.github.com/en/rest/releases/releases#get-the-latest-release)

`BRIEF_SIGN_IDENTITY` sélectionne ton certificat Developer ID à partir du Trousseau. `BRIEF_NOTARY_PROFILE` active la notarisation via le profil Apple local choisi. La commande de build reste locale tant que ce profil est absent. Elle ne publie pas sur GitHub.

Le ZIP de la version 0.1.1 est un paquet d’essai avec une signature ad hoc. La connexion avec un vrai compte ChatGPT et la génération NQ/ES ont été vérifiées sur cette version. L’installation après notarisation et l’ouverture d’un export sur un poste Windows restent à vérifier.
