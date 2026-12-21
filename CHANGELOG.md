# Changelog

## [1.1.1](https://github.com/werf/nelm-operator/compare/v1.1.0...v1.1.1) (2026-12-21)


### Bug Fixes

* avoid long delays after losing a release lock ([#37](https://github.com/werf/nelm-operator/issues/37)) ([5f49c4f](https://github.com/werf/nelm-operator/commit/5f49c4f3fff7e3e9119092e2a9a26b7e8295e848))
* keep release locks exclusive and avoid hangs after lease loss ([#35](https://github.com/werf/nelm-operator/issues/35)) ([87a3ccb](https://github.com/werf/nelm-operator/commit/87a3ccbc6aa878c1b6e666d290668ac04bd91f98))

## [1.1.0](https://github.com/werf/nelm-operator/compare/v1.0.0...v1.1.0) (2026-11-30)


### Features

* add the werf.io/delete-on annotation (werf/nelm[#832](https://github.com/werf/nelm-operator/issues/832)) ([84c427f](https://github.com/werf/nelm-operator/commit/84c427faca43f11c5c59726d50240c260103ff42))
* add the werf.io/triggers-release annotation (werf/nelm[#779](https://github.com/werf/nelm-operator/issues/779)) ([84c427f](https://github.com/werf/nelm-operator/commit/84c427faca43f11c5c59726d50240c260103ff42))
* select the Helm chart layer of chart.oci by default ([#23](https://github.com/werf/nelm-operator/issues/23)) ([d283d79](https://github.com/werf/nelm-operator/commit/d283d79211d8f6de8288ceead7e9db4bf2d75be7))
* update Nelm and render TypeScript charts with Node.js ([#30](https://github.com/werf/nelm-operator/issues/30)) ([84c427f](https://github.com/werf/nelm-operator/commit/84c427faca43f11c5c59726d50240c260103ff42))


### Bug Fixes

* allow recreating resources with helm.sh/resource-policy (werf/nelm[#781](https://github.com/werf/nelm-operator/issues/781)) ([84c427f](https://github.com/werf/nelm-operator/commit/84c427faca43f11c5c59726d50240c260103ff42))
* allow upgrades from legacy delete-dependency annotations (werf/nelm[#755](https://github.com/werf/nelm-operator/issues/755)) ([84c427f](https://github.com/werf/nelm-operator/commit/84c427faca43f11c5c59726d50240c260103ff42))
* apply export-values and import-values to values, secret values and set values (werf/nelm[#773](https://github.com/werf/nelm-operator/issues/773)) ([84c427f](https://github.com/werf/nelm-operator/commit/84c427faca43f11c5c59726d50240c260103ff42))
* apply export-values from chart values regardless of dependency order (werf/nelm[#804](https://github.com/werf/nelm-operator/issues/804)) ([84c427f](https://github.com/werf/nelm-operator/commit/84c427faca43f11c5c59726d50240c260103ff42))
* apply export-values from user values to a dependency out of version range (werf/nelm[#791](https://github.com/werf/nelm-operator/issues/791)) ([84c427f](https://github.com/werf/nelm-operator/commit/84c427faca43f11c5c59726d50240c260103ff42))
* apply secret-values.yaml of v3 and undeclared subcharts (werf/nelm[#795](https://github.com/werf/nelm-operator/issues/795)) ([84c427f](https://github.com/werf/nelm-operator/commit/84c427faca43f11c5c59726d50240c260103ff42))
* cache validation schemas for 48h when spec.validation omits schemaCacheLifetime ([#26](https://github.com/werf/nelm-operator/issues/26)) ([33bc3a1](https://github.com/werf/nelm-operator/commit/33bc3a1dc7df7da03eed6012f9dd3720e8ed37d4))
* confirm Unknown resources with a live GET when waiting for deletion (werf/nelm[#793](https://github.com/werf/nelm-operator/issues/793)) ([84c427f](https://github.com/werf/nelm-operator/commit/84c427faca43f11c5c59726d50240c260103ff42))
* delete resources of the last deployed revision after a pending or failed revision (werf/nelm[#792](https://github.com/werf/nelm-operator/issues/792)) ([84c427f](https://github.com/werf/nelm-operator/commit/84c427faca43f11c5c59726d50240c260103ff42))
* deploy charts whose source sets valuesFiles ([#24](https://github.com/werf/nelm-operator/issues/24)) ([e0b0f07](https://github.com/werf/nelm-operator/commit/e0b0f07620ae39ec7d7812a1beb4ebd9364ee7d4))
* deploy fails when the history limit prunes an earlier deployed revision (werf/nelm[#841](https://github.com/werf/nelm-operator/issues/841)) ([84c427f](https://github.com/werf/nelm-operator/commit/84c427faca43f11c5c59726d50240c260103ff42))
* do not report a just-updated Deployment ready before its rollout (werf/nelm[#843](https://github.com/werf/nelm-operator/issues/843)) ([84c427f](https://github.com/werf/nelm-operator/commit/84c427faca43f11c5c59726d50240c260103ff42))
* do not wait for removed PVCs and PVs to disappear (werf/nelm[#777](https://github.com/werf/nelm-operator/issues/777)) ([84c427f](https://github.com/werf/nelm-operator/commit/84c427faca43f11c5c59726d50240c260103ff42))
* export root chart globals from export-values of nested charts (werf/nelm[#794](https://github.com/werf/nelm-operator/issues/794)) ([84c427f](https://github.com/werf/nelm-operator/commit/84c427faca43f11c5c59726d50240c260103ff42))
* fail fast on ReplicaSet pod-create errors (werf/nelm[#780](https://github.com/werf/nelm-operator/issues/780)) ([84c427f](https://github.com/werf/nelm-operator/commit/84c427faca43f11c5c59726d50240c260103ff42))
* give secret values their documented precedence (werf/nelm[#772](https://github.com/werf/nelm-operator/issues/772)) ([84c427f](https://github.com/werf/nelm-operator/commit/84c427faca43f11c5c59726d50240c260103ff42))
* keep at most 10 release revisions when spec.releaseStorage is not set (werf/nelm@65c01393d) ([84c427f](https://github.com/werf/nelm-operator/commit/84c427faca43f11c5c59726d50240c260103ff42))
* lookalike keys such as werf-io/weight no longer act as werf.io/* and helm.sh/* annotations (werf/nelm[#799](https://github.com/werf/nelm-operator/issues/799)) ([84c427f](https://github.com/werf/nelm-operator/commit/84c427faca43f11c5c59726d50240c260103ff42))
* make export-values precedence consistent across all values layers (werf/nelm[#774](https://github.com/werf/nelm-operator/issues/774)) ([84c427f](https://github.com/werf/nelm-operator/commit/84c427faca43f11c5c59726d50240c260103ff42))
* mark revisions left pending by an interrupted deploy as failed (werf/nelm[#798](https://github.com/werf/nelm-operator/issues/798)) ([84c427f](https://github.com/werf/nelm-operator/commit/84c427faca43f11c5c59726d50240c260103ff42))
* release is never up to date after a rollback (werf/nelm[#842](https://github.com/werf/nelm-operator/issues/842)) ([84c427f](https://github.com/werf/nelm-operator/commit/84c427faca43f11c5c59726d50240c260103ff42))
* remove spec.provenance and spec.tracking.podLogs, which had no effect ([#32](https://github.com/werf/nelm-operator/issues/32)) ([ac7ccb4](https://github.com/werf/nelm-operator/commit/ac7ccb47630554b26e17acf5d376ead9d5467487))
* restore WERF_SECRET_KEY after actions instead of leaking it into the process (werf/nelm[#788](https://github.com/werf/nelm-operator/issues/788)) ([84c427f](https://github.com/werf/nelm-operator/commit/84c427faca43f11c5c59726d50240c260103ff42))
* skip no-op deploy of a chart with an internal state=ready deploy-dependency (werf/nelm[#789](https://github.com/werf/nelm-operator/issues/789)) ([84c427f](https://github.com/werf/nelm-operator/commit/84c427faca43f11c5c59726d50240c260103ff42))
* stop leaking informers after tracking (werf/nelm[#813](https://github.com/werf/nelm-operator/issues/813)) ([84c427f](https://github.com/werf/nelm-operator/commit/84c427faca43f11c5c59726d50240c260103ff42))
* treat incomplete resource dependencies as internal (werf/nelm[#769](https://github.com/werf/nelm-operator/issues/769)) ([84c427f](https://github.com/werf/nelm-operator/commit/84c427faca43f11c5c59726d50240c260103ff42))
* turn spec.tracking.finalTracking off by default and apply it to install and upgrade ([#27](https://github.com/werf/nelm-operator/issues/27)) ([a422919](https://github.com/werf/nelm-operator/commit/a42291993dbf48f313633f04ecbad3d5b07e3693))
* uninstall.deleteNamespace hangs when the Release is in that namespace ([#28](https://github.com/werf/nelm-operator/issues/28)) ([c4f98f8](https://github.com/werf/nelm-operator/commit/c4f98f81d90e023e891cc6a8778baab3bc625e31))
* v3 charts import values and warn about ignored export-values (werf/nelm[#803](https://github.com/werf/nelm-operator/issues/803)) ([84c427f](https://github.com/werf/nelm-operator/commit/84c427faca43f11c5c59726d50240c260103ff42))
* warn when a resource being deployed is already being deleted (werf/nelm[#790](https://github.com/werf/nelm-operator/issues/790)) ([84c427f](https://github.com/werf/nelm-operator/commit/84c427faca43f11c5c59726d50240c260103ff42))

## [1.0.0](https://github.com/werf/nelm-operator/compare/v1.0.0-alpha.1...v1.0.0) (2026-10-09)


### Features

* package and upload charts with nelm ([f69fa16](https://github.com/werf/nelm-operator/commit/f69fa16bcd9c51bc2e36a71f7ecd46ae2d8d0198))
* release as 1.0.0 and install with nelm ([ced6af8](https://github.com/werf/nelm-operator/commit/ced6af85eedf0a9ddac448f4d7d828c3eb14bee7))
* release as 1.0.0 and install with nelm ([e783410](https://github.com/werf/nelm-operator/commit/e7834104bf7b2bebd42dd1ca7d8e05ffec5908fa))


### Bug Fixes

* depend on the nelm commit that fixes remote chart downloads ([988bdb9](https://github.com/werf/nelm-operator/commit/988bdb9cac3e97a0431e25b71ca3ac43bbae64b9))
* track the released image tag where release-please can reach it ([9dfa730](https://github.com/werf/nelm-operator/commit/9dfa7300b5376464519a10107f71af6665edc736))


### Miscellaneous Chores

* release 1.0.0 ([d1f677c](https://github.com/werf/nelm-operator/commit/d1f677c3fd0d1b4ed6ff4b5b68c9d0c47262c7f7))

## 1.0.0-alpha.1 (2026-10-09)


### Features

* add charts to deploy nelm-source-controller and 3p-helm-controller ([#1](https://github.com/werf/nelm-operator/issues/1)) ([6a4dda6](https://github.com/werf/nelm-operator/commit/6a4dda6e68ad54999339f783bdd27e79143efc72))
* add serviceAccountName impersanate support ([#8](https://github.com/werf/nelm-operator/issues/8)) ([7a6a06c](https://github.com/werf/nelm-operator/commit/7a6a06c1a98c7e68a3ac666c1394873c0034fb1e))
* add spec.diffPatches ([0141c4f](https://github.com/werf/nelm-operator/commit/0141c4f3ef1c00f498615e80416772fab775d8c8))
* add spec.diffPatches ([e38489f](https://github.com/werf/nelm-operator/commit/e38489fe93a462d3be3d3c94d899d4c711672735))
* add spec.renderPatches support ([#15](https://github.com/werf/nelm-operator/issues/15)) ([a194dd9](https://github.com/werf/nelm-operator/commit/a194dd9ac3e35fa4c00d9dbbfe66c19db57d8ae6))
* adopt the release-please setup used by werf/nelm ([ec25b01](https://github.com/werf/nelm-operator/commit/ec25b018e2db2b6c16d4c0633a39776451923ad4))
* bundle Deno binary into the operator image ([6e77428](https://github.com/werf/nelm-operator/commit/6e774287ab96a3bb6126b4edf7301912451928d2))
* create umbrella nelm-operator chart ([#7](https://github.com/werf/nelm-operator/issues/7)) ([6e81895](https://github.com/werf/nelm-operator/commit/6e81895074f630418a95fc5b2aefc36cbb497119))
* embed kubeconform schemas ([#12](https://github.com/werf/nelm-operator/issues/12)) ([40dcad1](https://github.com/werf/nelm-operator/commit/40dcad1c37cc7e3832e1cb4f1faad1102ddf5b92))
* flatten Release.spec.chart.spec ([1bb324d](https://github.com/werf/nelm-operator/commit/1bb324dc440350780b83e1f8141e69577bd59a3a))
* flatten Release.spec.chart.spec ([4d24fd4](https://github.com/werf/nelm-operator/commit/4d24fd4bf525009e6c8b7256b6dd82beac5c772d))
* implement indexers for sources and config dependencies ([#9](https://github.com/werf/nelm-operator/issues/9)) ([18731f5](https://github.com/werf/nelm-operator/commit/18731f558ff36c8eaac8e2db8f9c4f2cecea9397))
* keep the released version in the repository ([5ea6876](https://github.com/werf/nelm-operator/commit/5ea68769bb204eeab28e6387f8fc73728722e7b7))
* nelm operator v0.1.0 ([4840ace](https://github.com/werf/nelm-operator/commit/4840ace2451c13392d9c416a56716cfe12a96651))
* nelm operator v0.1.0 ([f87e6c6](https://github.com/werf/nelm-operator/commit/f87e6c69894d9431912cecb86bffdacf2a946119))
* publish image, charts and installer from a version tag ([df12fc6](https://github.com/werf/nelm-operator/commit/df12fc6498b4cb3eb16894ad36f5cdec4eb98d07))


### Bug Fixes

* change some keys in spec from `flag: true` to `noFlag: false` by  default ([9713965](https://github.com/werf/nelm-operator/commit/971396511b834b729bad56e15005284d95a18197))
* change some keys in spec from `flag: true` to `noFlag: false` by default ([5e683be](https://github.com/werf/nelm-operator/commit/5e683be967f8ef2c789ad769714a30e0528bab63))
* close the remaining gaps in the release workflows ([5c37e10](https://github.com/werf/nelm-operator/commit/5c37e10cc92f1424c5981c43a2cf97fb9a5d000f))
* correct the concurrency knob and make the umbrella chart self-contained ([f8b872f](https://github.com/werf/nelm-operator/commit/f8b872ff65ca50745f570ed8002da83507c0f478))
* cross-compile the arm64 image instead of emulating it ([a8e93dc](https://github.com/werf/nelm-operator/commit/a8e93dcf0fa8a6f4f5d022ea8753f014bcf1bf7d))
* harden the release pipeline and correct the docs ([77168e9](https://github.com/werf/nelm-operator/commit/77168e9f68bbed28cb9244c301af195a325c9b1c))
* make the linter pass on main ([84cd901](https://github.com/werf/nelm-operator/commit/84cd901d049f6ec5febd19299d364eeef3803ea8))
* optimize local validation args ([#14](https://github.com/werf/nelm-operator/issues/14)) ([fc5607c](https://github.com/werf/nelm-operator/commit/fc5607cab853a3819d7dbbcb108e14ab1eefaad7))
* point the kustomize manifests at the real image repository ([1b467c6](https://github.com/werf/nelm-operator/commit/1b467c6d5a91f499fa0c62c51d943ba570a89625))
* regenerate chart CRD and keep it in sync with the generated one ([0d4e9b9](https://github.com/werf/nelm-operator/commit/0d4e9b9d40d9634291c7844399e32c63164a6965))
* status synced with releases and release ownserhip ([086c80b](https://github.com/werf/nelm-operator/commit/086c80b88eb7b7b4bf903cdea6815399c29c7bbf))
* status synced with releases and release ownserhip ([a5ec0a3](https://github.com/werf/nelm-operator/commit/a5ec0a34e7b294c020e391490ad82744993485b2))


### Miscellaneous Chores

* release 1.0.0-alpha.1 ([0f534ea](https://github.com/werf/nelm-operator/commit/0f534ea8198ae43b3c66884b6166a85262f5ac30))
