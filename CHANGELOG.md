## [0.7.1](https://github.com/rapaglaz/clonejail/compare/v0.7.0...v0.7.1) (2027-01-02)

### Features

* **BREAKING** make help and version options only ([#80](https://github.com/rapaglaz/clonejail/issues/80)) ([2cc8f7c](https://github.com/rapaglaz/clonejail/commit/2cc8f7c451c60777f0749d17adbc13272a8d1d48))
  use `clonejail --help` and `clonejail --version` instead of `clonejail help` and `clonejail version`
* show the images of clonejail with a new command ([#79](https://github.com/rapaglaz/clonejail/issues/79)) ([2635f15](https://github.com/rapaglaz/clonejail/commit/2635f159f742a48aa3f4f6524220d6ea05912c3b))

### Bug Fixes

* make the image table of clean --all clearer ([#78](https://github.com/rapaglaz/clonejail/issues/78)) ([3a676c8](https://github.com/rapaglaz/clonejail/commit/3a676c8bada4912785aed9bc60fd0a299526c505))

## [0.7.0](https://github.com/rapaglaz/clonejail/compare/v0.6.2...v0.7.0) (2026-12-31)

### Features

* improve the colours in the lists of clean and purge ([#75](https://github.com/rapaglaz/clonejail/issues/75)) ([2015bc6](https://github.com/rapaglaz/clonejail/commit/2015bc631138114489c52b18b52e17ac42acec2e))
* remove all images with clean --all ([#76](https://github.com/rapaglaz/clonejail/issues/76)) ([4067e0b](https://github.com/rapaglaz/clonejail/commit/4067e0bb055fe2c04cf8ba9f718e189e03efbcc1))
* show the help of each command ([#69](https://github.com/rapaglaz/clonejail/issues/69)) ([57a340e](https://github.com/rapaglaz/clonejail/commit/57a340ea2ee2cf1e5380d677ab678afb446df42f))
* show the lists of clean and purge as tables ([#73](https://github.com/rapaglaz/clonejail/issues/73)) ([16553b1](https://github.com/rapaglaz/clonejail/commit/16553b197b35355679c19511d87af33a50aff91a))
* show the space of images in doctor and clean ([#71](https://github.com/rapaglaz/clonejail/issues/71)) ([8bc3321](https://github.com/rapaglaz/clonejail/commit/8bc332127c934e0490cbb4eb74f3ceee8d90d4db))

### Bug Fixes

* remove old images in clean ([#68](https://github.com/rapaglaz/clonejail/issues/68)) ([c0a0054](https://github.com/rapaglaz/clonejail/commit/c0a0054fd932f2c82451bebacce49bec24076562))

### Documentation

* keep the old program when a download fails ([#72](https://github.com/rapaglaz/clonejail/issues/72)) ([5c90cea](https://github.com/rapaglaz/clonejail/commit/5c90cea4de1c5c4cd634861289555a3b6f3cfd5f))
* remove all images in the uninstall steps ([#74](https://github.com/rapaglaz/clonejail/issues/74)) ([98e51d9](https://github.com/rapaglaz/clonejail/commit/98e51d9d0ce5473d5612322a2f115719831c5953))
* simplify the download of the program ([#70](https://github.com/rapaglaz/clonejail/issues/70)) ([b0d15b0](https://github.com/rapaglaz/clonejail/commit/b0d15b0c0ba9da7ec32809ab0c764d8ad46ef16e))

## [0.6.2](https://github.com/rapaglaz/clonejail/compare/v0.6.1...v0.6.2) (2026-12-30)

### Bug Fixes

* correct the start and the download scripts of the image ([#66](https://github.com/rapaglaz/clonejail/issues/66)) ([ab5aee0](https://github.com/rapaglaz/clonejail/commit/ab5aee0778b20af580aa44270d080eda4fbdab55))

## [0.6.1](https://github.com/rapaglaz/clonejail/compare/v0.6.0...v0.6.1) (2026-12-30)

### Bug Fixes

* correct messages, exit codes and link checks ([5376988](https://github.com/rapaglaz/clonejail/commit/537698854b7decb6b7c6896c552907373023e369))
* warn in doctor when macOS does not forward IPv4 ([b512558](https://github.com/rapaglaz/clonejail/commit/b512558bca7a023f5bcaaff80185dbbed11db7b9))

### Documentation

* name submodules in the list of yellow lines ([06128c8](https://github.com/rapaglaz/clonejail/commit/06128c8c542f10e3c4cf7125a0edcf78c0853910))

## [0.6.0](https://github.com/rapaglaz/clonejail/compare/v0.5.2...v0.6.0) (2026-12-30)

### Features

* check user namespaces and mount options before the editor starts ([#59](https://github.com/rapaglaz/clonejail/issues/59)) ([462c82c](https://github.com/rapaglaz/clonejail/commit/462c82cb89d492a2221e862aebdc6102d86cd805))
* open merge requests of GitLab and Forgejo ([#57](https://github.com/rapaglaz/clonejail/issues/57)) ([8662f55](https://github.com/rapaglaz/clonejail/commit/8662f5588fed1c3ed3584ca857632af94c9f3917))
* warn about submodules that are not downloaded ([#61](https://github.com/rapaglaz/clonejail/issues/61)) ([c420aed](https://github.com/rapaglaz/clonejail/commit/c420aedb82c5fef486c11412a18cba8755496cf4))

## [0.5.2](https://github.com/rapaglaz/clonejail/compare/v0.5.1...v0.5.2) (2026-12-29)

### Bug Fixes

* disable user namespaces in both VMs ([#53](https://github.com/rapaglaz/clonejail/issues/53)) ([483a9ce](https://github.com/rapaglaz/clonejail/commit/483a9ce4df28a9f7a8e8699325df7a0c95e0b4b1))
* keep a finished download when the terminal is stopped ([#48](https://github.com/rapaglaz/clonejail/issues/48)) ([419fc3c](https://github.com/rapaglaz/clonejail/commit/419fc3ce921f1f7c4e03516d50da1373b064cbc9))
* keep an image builder that was stopped ([#50](https://github.com/rapaglaz/clonejail/issues/50)) ([749bc87](https://github.com/rapaglaz/clonejail/commit/749bc878eaf3d27a632583ab2cb4f91790efe371))
* keep the ports open and name a silent editor ([#51](https://github.com/rapaglaz/clonejail/issues/51)) ([ccf3c49](https://github.com/rapaglaz/clonejail/commit/ccf3c49a5237b8449170183a3e01ea113b0774ed))
* mount writable places with nosuid and nodev ([#54](https://github.com/rapaglaz/clonejail/issues/54)) ([ac2f679](https://github.com/rapaglaz/clonejail/commit/ac2f679d7d0f96715fe3dce9ee8002a1d81144cd))
* refuse links to other pages of GitHub ([#52](https://github.com/rapaglaz/clonejail/issues/52)) ([624ea05](https://github.com/rapaglaz/clonejail/commit/624ea059e8d902e343684fcdebdf869dd6e95925))
* remove the VM after Ctrl+\ ([#49](https://github.com/rapaglaz/clonejail/issues/49)) ([668e13d](https://github.com/rapaglaz/clonejail/commit/668e13d8e5ad41a777143ddd5a2effe513321a2c))
* remove the mise task from the fish instructions ([#47](https://github.com/rapaglaz/clonejail/issues/47)) ([4f6d5ad](https://github.com/rapaglaz/clonejail/commit/4f6d5adc1e739381395ea79d77c38e15e2731682))
* set no_new_privs for the editor ([#55](https://github.com/rapaglaz/clonejail/issues/55)) ([2cfefb3](https://github.com/rapaglaz/clonejail/commit/2cfefb3ac0151b764461fbfa3769608d7ad62b45))
* warn about a builder that may still run after a failed build ([#56](https://github.com/rapaglaz/clonejail/issues/56)) ([2e25529](https://github.com/rapaglaz/clonejail/commit/2e2552950874268a3276ccf12a53aa085cfcf84d))

## [0.5.1](https://github.com/rapaglaz/clonejail/compare/v0.5.0...v0.5.1) (2026-12-28)

### Bug Fixes

* show how to install the completions ([#45](https://github.com/rapaglaz/clonejail/issues/45)) ([0c3be98](https://github.com/rapaglaz/clonejail/commit/0c3be981c287e44668d56c28ee332c3522112854))

## [0.5.0](https://github.com/rapaglaz/clonejail/compare/v0.4.1...v0.5.0) (2026-12-28)

### Features

* highlight the important messages of a session ([#35](https://github.com/rapaglaz/clonejail/issues/35)) ([856cbd7](https://github.com/rapaglaz/clonejail/commit/856cbd7ad3458939c0bc079d28d9c818a808fe56))
* print shell completions for bash, zsh and fish ([#38](https://github.com/rapaglaz/clonejail/issues/38)) ([96e29c0](https://github.com/rapaglaz/clonejail/commit/96e29c0eccc14047555a034d515c678658d13a1b))
* say why a session ended on its own ([#43](https://github.com/rapaglaz/clonejail/issues/43)) ([e664bd4](https://github.com/rapaglaz/clonejail/commit/e664bd41a3290a39149854984db55ad2737d78f1))
* start the Apple service automatically ([#33](https://github.com/rapaglaz/clonejail/issues/33)) ([20bd113](https://github.com/rapaglaz/clonejail/commit/20bd1134c4874a1aeba02224cda0920fab92cff0))

### Bug Fixes

* limit the disk space that the editor VM can use ([#39](https://github.com/rapaglaz/clonejail/issues/39)) ([b095652](https://github.com/rapaglaz/clonejail/commit/b0956520f93f360a944b7b099567c87d1da4fd04))
* limit the download VM and keep the editor reachable ([#42](https://github.com/rapaglaz/clonejail/issues/42)) ([4893658](https://github.com/rapaglaz/clonejail/commit/489365875fae5b2311b6cdba5e5b1f1bdddaf7d2))
* remove the VM while the terminal is stopped ([#41](https://github.com/rapaglaz/clonejail/issues/41)) ([f1ef49d](https://github.com/rapaglaz/clonejail/commit/f1ef49d471f17a59b17722d03f9f68fc16a3d1e1))
* stop an open command that hangs ([#37](https://github.com/rapaglaz/clonejail/issues/37)) ([c7ffd3a](https://github.com/rapaglaz/clonejail/commit/c7ffd3a7919e6078a218bc596c1ade8bdd6cb591))

### Documentation

* remove the outdated note about Firefox Developer Edition ([#34](https://github.com/rapaglaz/clonejail/issues/34)) ([9e4e15e](https://github.com/rapaglaz/clonejail/commit/9e4e15e1f7b9104d16143ab625640a6f8d56cb02))
* shorten the instructions for coding agents ([a5eaedf](https://github.com/rapaglaz/clonejail/commit/a5eaedf0cc261aea739abf8a3daa3cecba768ba4))
* split the README ([#32](https://github.com/rapaglaz/clonejail/issues/32)) ([3e8f5cb](https://github.com/rapaglaz/clonejail/commit/3e8f5cb09fb620ed475123f79d7ddeba58376ef0))

## [0.4.1](https://github.com/rapaglaz/clonejail/compare/v0.4.0...v0.4.1) (2026-12-26)

### Bug Fixes

* do not blame the browser after Ctrl+C ([#25](https://github.com/rapaglaz/clonejail/issues/25)) ([ec7a720](https://github.com/rapaglaz/clonejail/commit/ec7a720c58c5416359e1437d8e14c2ecb9eef092))
* do not call a browser in another directory missing ([#28](https://github.com/rapaglaz/clonejail/issues/28)) ([38fc321](https://github.com/rapaglaz/clonejail/commit/38fc321de43796cf0541a7f6583cc651ddb564de))
* do not call the service stopped after Ctrl+C ([#27](https://github.com/rapaglaz/clonejail/issues/27)) ([159ff96](https://github.com/rapaglaz/clonejail/commit/159ff962e9be3c2c20c852267a91338266b50482))
* do not promise that Chrome opens ([#26](https://github.com/rapaglaz/clonejail/issues/26)) ([42accd4](https://github.com/rapaglaz/clonejail/commit/42accd4ebb04a115653714072c3599c82c720d64))

## [0.4.0](https://github.com/rapaglaz/clonejail/compare/v0.3.0...v0.4.0) (2026-12-26)

### Features

* open the code of a GitHub pull request ([#20](https://github.com/rapaglaz/clonejail/issues/20)) ([12b0755](https://github.com/rapaglaz/clonejail/commit/12b075570622a66434792aae2f05984722335922))
* open the editor in the default browser of macOS ([#22](https://github.com/rapaglaz/clonejail/issues/22)) ([4ce4401](https://github.com/rapaglaz/clonejail/commit/4ce440109b8a156bdff0472f243e3944c9c8b206))
* skip the installation with --no-install ([#21](https://github.com/rapaglaz/clonejail/issues/21)) ([694d17f](https://github.com/rapaglaz/clonejail/commit/694d17fadd01ef2c0a636095b5ab8b168397bfc7))

### Bug Fixes

* remove gray text that dark themes hide ([#19](https://github.com/rapaglaz/clonejail/issues/19)) ([7c70187](https://github.com/rapaglaz/clonejail/commit/7c70187cfdac6ef5ed9fbe8322d4809336365362))

## [0.3.0](https://github.com/rapaglaz/clonejail/compare/v0.2.0...v0.3.0) (2026-12-26)

### Features

* accept the options before the URL and the name ([#14](https://github.com/rapaglaz/clonejail/issues/14)) ([947ac1f](https://github.com/rapaglaz/clonejail/commit/947ac1f114cd0b6eae78274689efc3efd8940f76))
* group the help and add examples ([#15](https://github.com/rapaglaz/clonejail/issues/15)) ([0739454](https://github.com/rapaglaz/clonejail/commit/0739454efd6a30008a31909d90fd3d79fa36996e))
* show the help in colour ([#13](https://github.com/rapaglaz/clonejail/issues/13)) ([90c24c4](https://github.com/rapaglaz/clonejail/commit/90c24c4928e8b912717049c09f5bb01c76d7134f))
* show the result of doctor in columns ([#16](https://github.com/rapaglaz/clonejail/issues/16)) ([e877343](https://github.com/rapaglaz/clonejail/commit/e87734328efed83b732a6387a904ca1d4608c625))

### Bug Fixes

* offer no options after a surplus argument ([#17](https://github.com/rapaglaz/clonejail/issues/17)) ([95a85d3](https://github.com/rapaglaz/clonejail/commit/95a85d3acce4b709e168e339b0211628c51ac2f7))

## [0.2.0](https://github.com/rapaglaz/clonejail/compare/v0.1.0...v0.2.0) (2026-12-25)

### Features

* choose the browser of the editor ([#10](https://github.com/rapaglaz/clonejail/issues/10)) ([6ae5421](https://github.com/rapaglaz/clonejail/commit/6ae5421861ba76e6788fae743626c7a2e07f038a))

## [0.1.0](https://github.com/rapaglaz/clonejail/releases/tag/v0.1.0) (2026-12-25)

### Features

* add disposable Apple VMs with saved sessions ([#1](https://github.com/rapaglaz/clonejail/issues/1)) ([fad209b](https://github.com/rapaglaz/clonejail/commit/fad209b31621c2d59a959d635d7b30df53d8515d))
* add own keyboard shortcuts to the editor ([#5](https://github.com/rapaglaz/clonejail/issues/5)) ([24b3bdb](https://github.com/rapaglaz/clonejail/commit/24b3bdb75cf0a69308dd6373945a894566a0b382))
* install dependencies with Bun ([#7](https://github.com/rapaglaz/clonejail/issues/7)) ([d8c6131](https://github.com/rapaglaz/clonejail/commit/d8c61318d55e0906b98531199220ac55dec45139))
* open the editor in English with own settings ([#2](https://github.com/rapaglaz/clonejail/issues/2)) ([5f5c16b](https://github.com/rapaglaz/clonejail/commit/5f5c16bda6f47fdbe1d9229f0d7cce71df43b1af))

### Bug Fixes

* make Bun projects work in the offline editor ([#8](https://github.com/rapaglaz/clonejail/issues/8)) ([f1fc856](https://github.com/rapaglaz/clonejail/commit/f1fc8563b0112c2bf68818d3ad6ea519ab0ee8ff))
* remove nothing when the list of sessions is not visible ([#3](https://github.com/rapaglaz/clonejail/issues/3)) ([f9a804c](https://github.com/rapaglaz/clonejail/commit/f9a804c91b10fa72027cbeec1f7b502caddb579b))

### Documentation

* explain the installation for new users ([#6](https://github.com/rapaglaz/clonejail/issues/6)) ([b9a07b3](https://github.com/rapaglaz/clonejail/commit/b9a07b37b2f17fd89863e0b44c3c03ebbeb6ac23))

