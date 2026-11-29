# Brief Studio

Brief Studio génère des briefs en français sur les futures NQ et ES avec ChatGPT, Claude ou Gemini. La version web locale fonctionne depuis un navigateur sur macOS et Windows. Chaque brief peut aussi être exporté en HTML autonome pour la lecture hors ligne.

[Télécharger la dernière version stable](https://github.com/vbmm/brief-studio/releases/latest) · [Voir toutes les versions](https://github.com/vbmm/brief-studio/releases) · [Licence MIT](LICENSE)

## Lancer la version web locale

Les ZIP Mac ciblent macOS 12 Monterey et les versions ultérieures. Choisis ARM64 sur Apple Silicon et x64 sur Mac Intel.

1. Décompresse le ZIP correspondant à ton système et à ton processeur. Sur Windows, ouvre **Brief-Studio-Web.exe**. Sur Mac, ouvre **Ouvrir-Brief-Studio.command**.
2. Garde la fenêtre de lancement ouverte. Ton navigateur affiche Brief Studio. Si besoin, ouvre l’adresse indiquée dans la fenêtre de lancement.
3. En séance, ouvre **Nouveau brief** et choisis un fournisseur déjà configuré ou **Copier-coller · sans clé API**.

Au premier lancement, **Bien démarrer** s’ouvre automatiquement. Choisis **Terminer le guide** pour que l’app mémorise sa fin. Avec **Plus tard**, le guide s’ouvrira au prochain lancement. Tu peux le rouvrir depuis la bibliothèque. Avec une bibliothèque vide, choisis **Créer un brief** ou **Voir un exemple**. Ensuite, Brief Studio ouvre le dernier brief et la recherche de la bibliothèque permet de retrouver les précédents.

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

Utilise la réponse avant l’expiration indiquée. Si les cotations ont vieilli ou que la séance a fermé, prépare à nouveau le prompt ou génère la synthèse de marché fermé. Ce mode demande un aller-retour dans le chat. La planification utilise une connexion ChatGPT ou une clé API. [Skills dans Claude](https://support.claude.com/en/articles/12512180-use-skills-in-claude) · [Gems dans Gemini](https://support.google.com/gemini/answer/15146780)

### Planifier un brief

Ouvre **Planification** après avoir configuré ton fournisseur. Choisis l’heure, le fuseau, les jours, le fournisseur, le modèle et le mode GEX. Autorise l’utilisation automatique de ce compte ou de cette clé et des sources actives, puis clique sur **Enregistrer et activer**. La planification est désactivée au premier lancement. **Mettre en pause** suspend les prochains départs. Après la déconnexion du compte choisi ou le remplacement de sa clé, confirme à nouveau la planification. [Conditions de connexion ChatGPT](https://openai.com/policies/sign-in-with-chatgpt-terms/)

Laisse le lanceur ouvert et l’ordinateur éveillé à l’heure choisie. Le navigateur peut être fermé. Le dernier résultat et le prochain départ sont affichés dans **Planification**. Les briefs sont enregistrés dans la bibliothèque de l’app. Les créneaux passés de plus de cinq minutes sont ignorés. Le modèle doit rester disponible sur ton compte.

### Contexte du brief et historique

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

Dans **Sources**, configure chaque service séparément. **Enregistrer** active la source. **Tester** effectue une lecture et indique le nombre de résultats récents. **Déconnecter** efface les paramètres de cette source.

- **Discord.** Dans le portail développeur, crée une application et utilise le jeton de son bot. Un administrateur doit ajouter le bot au serveur et lui donner **Voir le salon** et **Voir les anciens messages** sur le salon visé. Active l’accès au contenu des messages pour l’application si ton bot peut en bénéficier. Dans Brief Studio, saisis le lien ou l’identifiant du salon et le jeton du bot. Pour la génération, sélectionne un salon dont tu peux transmettre des extraits au fournisseur IA choisi. Le brief et son export conservent les permaliens des messages. [Portail Discord](https://discord.com/developers/applications) · [Permissions](https://docs.discord.com/developers/resources/message#get-channel-messages) · [Accès au contenu](https://docs.discord.com/developers/events/gateway#message-content-intent)
- **X.** Dans la console développeur X, utilise le jeton **Bearer** de ton application ayant accès à la recherche récente. Saisis entre un et cinq comptes publics séparés par des virgules, par exemple `@deitaone`. Chaque test et génération lit au plus 25 publications en une recherche. X peut débiter des crédits pour ces lectures. Les extraits publics retenus peuvent contextualiser le prompt, avec priorité aux titres pertinents de Walter. Le brief partagé affiche les liens des publications. [Console développeur X](https://developer.x.com/en/portal/dashboard) · [Recherche récente](https://docs.x.com/x-api/posts/search/quickstart/recent-search) · [Tarification](https://docs.x.com/x-api/getting-started/pricing)

**Discord avec un export.** Dans **Sources → Discord**, télécharge le modèle JSON et renseigne la date réelle de collecte dans `observedAt`. Dans `messages`, ajoute jusqu’à 20 objets contenant le permalien `url`, la date de publication `publishedAt` et le court extrait `text`. Utilise des dates ISO 8601 avec fuseau horaire et un fichier de 16 Kio maximum. **Importer un fichier Discord** ajoute ces messages au contexte tant que le relevé et les messages ont moins de 36 heures. Le fichier est prioritaire jusqu’à son retrait. Le convertisseur ci-dessous prend les captures JSONL d’un collecteur autorisé, dont le collecteur historique, et conserve uniquement les messages récents avec un permalien et une date de collecte cohérents.

```sh
python3 tools/export-discord-snapshot.py --input captures-discord.jsonl --output discord-snapshot.json
```

Si tu utilises déjà un collecteur X, **Sources → Importer un fichier X** accepte un instantané JSON local contenant les identifiants publics, les comptes, les dates et des extraits courts facultatifs. Les références de plus de 36 heures sont écartées. Le fichier prend la priorité sur l’API X tant qu’il est présent. Sur Mac comme sur Windows, le convertisseur Python peut lire la base et l’état du collecteur historique ou, avec `--bird-stdin`, une capture publique Bird. L’option `--include-excerpts` ajoute les extraits au relevé. Si ton collecteur est déjà planifié, il peut écrire atomiquement `x-snapshot.json` dans le profil local de Brief Studio. L’app relit ce fichier à chaque brief.

```sh
python3 tools/export-x-snapshot.py --database /chemin/market-posts.db \
  --health /chemin/health.json --accounts deitaone --include-excerpts --output x-snapshot.json
```

Sur Mac, **Sources → X → Actualiser Walter avec Bird** apparaît si la commande `bird` est déjà installée. Connecte-toi à X dans le profil Chrome configuré pour Bird, puis utilise le bouton avant de lancer le brief. Brief Studio récupère un lot de publications publiques récentes de `@deitaone`, avec leurs dates, permaliens et courts extraits. Le projet Bird d’origine est déprécié. Pour une nouvelle configuration, tu peux utiliser l’API officielle ou l’import. [Projet Bird d’origine](https://www.npmjs.com/package/@steipete/bird)

Avec ton compte Discord ouvert dans le navigateur, tu peux aussi sélectionner un message, copier son lien et coller un extrait dans **Nouveau brief → Contexte macro**, avec son permalien dans **Lien de la source**. [Copier un lien de message](https://support.discord.com/hc/en-us/articles/206346498-Where-can-I-find-my-User-Server-Message-ID)

**Garder le jeton sur cet ordinateur** conserve la connexion dans le coffre système du profil pour le prochain lancement. Sans cette option, le jeton reste actif jusqu’à l’arrêt du lanceur. Les anciens jetons enregistrés en clair sont migrés quand le coffre peut les stocker et les relire. Vérifie le statut indiqué par **Sources**. Les jetons servent uniquement à authentifier les requêtes vers leur connecteur.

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
