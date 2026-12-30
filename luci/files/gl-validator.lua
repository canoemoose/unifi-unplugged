-- GL's web server refuses text with anything but plain letters, digits and a few
-- signs in it, unless a file like this one says otherwise. These calls carry
-- names that people give; the controller checks them itself.
return {
	adopt = true,
	rename = true,
	snapshot_save = true,
	stage = true
}
