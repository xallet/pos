# Software Probe Driver

The Software Probe Driver is the reusable implementation selected by
registry-defined Package Observer Organizer Packages. Each definition checks
only the candidate paths provided by that Package and returns normalized
Package observations and declared relationships.

The driver has no software-family catalog. A registry Package can use the same
driver for browsers, editors, runtimes, or any other software it is allowed to
observe. The registry may install one definition per Package, or provide a
different grouping, without changing this driver or xalletd.
