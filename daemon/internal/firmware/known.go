package firmware

import "slices"

// known are the releases on Ubiquiti's public list on 30 Dec 2026, so that a
// file can be recognised with no internet. Only facts about them are here: the
// project never ships firmware.
var known = map[string][]Release{
	"USMINI": {
		{Version: "2.1.6.762", Released: "2025-08-25", Size: 512084, MD5: "82c9538c3aa47ee1d436c5c7b0451bbb",
			SHA256: "29b1ee914d2e56f04cb30b52bc02b9fce31a1b06f90855e6a1976939e05a777c",
			URL:    "https://fw-download.ubnt.com/data/unifi-firmware/9e78-USMINI-2.1.6-4cafc8c9-4830-41cf-afc4-ae678c19afed.bin"},
		{Version: "2.1.3.755", Released: "2025-05-21", Size: 504372, MD5: "9d00f7a645a1a0e03a2362f7ad8ef62c",
			SHA256: "e542c87c6e2d5331fdac20fc8b827afe7fc5c3e9f2d9c4854bcb9114e087e3e9",
			URL:    "https://fw-download.ubnt.com/data/unifi-firmware/e525-USMINI-2.1.3-44c6285e-b8d0-4540-9c6f-78835661b78f.bin"},
		{Version: "2.1.0.744", Released: "2024-09-30", Size: 503884, MD5: "de38be7bcafda41679480a46769e1c68",
			SHA256: "1dc9521bd6e49ff9d5a56367c960a34833c4142bc195f18976e0f44862503f9e",
			URL:    "https://fw-download.ubnt.com/data/unifi-firmware/7fb8-USMINI-2.1.0-e27cc6ce-eaa6-4269-a917-67263d3907c8.bin"},
		{Version: "2.0.9.742", Released: "2024-07-22", Size: 503552, MD5: "800245d8bc86a9c2f74ae7a28c8e2db3",
			SHA256: "4159ecc3c5750d6342a62b4965810945667310d644f088d2d456396939da8ddc",
			URL:    "https://fw-download.ubnt.com/data/unifi-firmware/cd56-USMINI-2.0.9-6c570e1e-882a-4174-a9aa-db397df567f0.bin"},
		{Version: "2.0.0.704", Released: "2023-07-04", Size: 504924, MD5: "38ab767367a84aa08f54235ba30c8113",
			SHA256: "33b23772e01781eb84b8057d68716c72b6b4eedf07f0daa75d0da4267e61618d",
			URL:    "https://fw-download.ubnt.com/data/unifi-firmware/f740-USMINI-2.0.0-5e6bd54a22654c89b5c6987d4183aa8e.bin"},
		{Version: "1.8.6.694", Released: "2022-07-12", Size: 504536, MD5: "457121a961be1ab74f1bd05771bb8867",
			SHA256: "f6bfc76da318dab3d1c837076e8bd262f4fc777bd9c80bf0b6942ca65a7e6e86",
			URL:    "https://fw-download.ubnt.com/data/unifi-firmware/5652-USMINI-1.8.6-1c337942167c49f28a38bb052c5d1a55.bin"},
		{Version: "1.8.5.687", Released: "2021-11-11", Size: 504352, MD5: "97816a68b7cee74e3f24f76505757ac3",
			SHA256: "8ae4fe7c178b8c19684e77ed9e1d0ef1848e93cf28c8fd1c8b45930d23bc6645",
			URL:    "https://fw-download.ubnt.com/data/unifi-firmware/e4b0-USMINI-1.8.5-45303316211d47f7b2ff11a0476d5b68.bin"},
		{Version: "1.8.4.674", Released: "2021-01-04", Size: 504828, MD5: "12ff73e4fe6cd53c854d17ff75c771a4",
			SHA256: "bdb2b0c2dd0980f16989c3b844985fb81407183cfd34ea0ea81b0189a1d9e0d3",
			URL:    "https://fw-download.ubnt.com/data/unifi-firmware/4e36-USMINI-1.8.4-d12d41bc0d1e4b42adc75f8030ceed07.bin"},
		{Version: "1.7.5.636", Released: "2020-06-29", Size: 504916, MD5: "0c9cbf9b4e0bc8ccfea5da3f42c35a01",
			SHA256: "cf6a05bf3b7c9b518c4b7eb8d93bdbbde0456b39214cae0eac1058771a580d89",
			URL:    "https://fw-download.ubnt.com/data/unifi-firmware/f192-USMINI-1.7.5-91538d99dd7c4fea859b4f9cb6ac4216.bin"},
		{Version: "1.6.3.574", Released: "2020-02-14", Size: 502064, MD5: "a37cbb345d7299a7e8acc7ea1ad27e26",
			SHA256: "0af65245ffccc1daf964ce92a63de40f152d42d7d63e50994607e4bb5bcc43ee",
			URL:    "https://fw-download.ubnt.com/data/unifi-firmware/a96e-USMINI-1.6.3-a4fb8871195143bb9db35d8a62e26e3d.bin"},
	},
}

// tested are the versions that this project has run on a real switch. Any other
// can be installed too, with a warning.
var tested = map[string][]string{
	"USMINI": {"2.1.6.762", "2.1.3.755"},
}

// Untested tells whether nobody has tried a version with this program.
func Untested(model, version string) bool {
	return !slices.Contains(tested[model], version)
}
