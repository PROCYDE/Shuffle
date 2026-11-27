// What the fork removes from the upstream frontend, see README.md.

export const modules = [
  // What users type into a search must not leave the installation.
  { match: /^algoliasearch(\/.*)?$/, use: 'noExternalSearch.js' },
  // licence badge
  { match: /\/Licensed\.jsx$/, use: 'Nothing.jsx' },
  // licensing system, AI requests and backups in the Shuffle cloud
  { match: /\/CloudSyncTab\.jsx$/, use: 'Nothing.jsx' },
  // external sales chat
  { match: /^react-driftjs$/, use: 'Nothing.jsx' },
]

export const patches = {
  'App.jsx': [
    {
      why: 'no advertising navigation for users who are not logged in',
      find: 'import Navbar from "./components/Navbar.jsx";',
      replace: 'const Navbar = () => null;',
    },
  ],
  'components/LeftSideBar.jsx': [
    {
      why: 'no switch to Shuffle Security: the logo opens the workflows',
      find: 'onClick={handleProductClick}',
      replace: 'onClick={() => navigate("/workflows")}',
    },
    {
      why: 'no arrow of the product switch',
      find: '{expandLeftNav && (\n                <ExpandMoreIcon\n                  sx={{\n                    fontSize: 16,',
      replace: '{false && (\n                <ExpandMoreIcon\n                  sx={{\n                    fontSize: 16,',
    },
    {
      why: 'no "Book a Demo"',
      find: '{userdata?.licensed !== true && !userdata?.org_status',
      replace: '{false && !userdata?.org_status',
    },
    { why: 'no app run limit', find: '{appRunLimit > 0 && (', replace: '{false && (' },
    {
      why: 'no usecases, they are templates for Shuffle Security',
      find: '    { label: "Usecases", to: "/usecases" },\n',
      replace: '',
    },
    {
      why: 'no partners',
      find: '    { tab: "partners", label: "Partners", to: isCloud ? "/partners" : "https://shuffler.io/partners", target: isCloud ? "_self" : "_blank" },\n',
      replace: '',
    },
    {
      why: 'no documentation in the user menu',
      find: 'handleClose();\n            }}\n            style={{fontSize: 18}}\n          >\n            <HelpOutlineIcon',
      replace: 'handleClose();\n            }}\n            style={{display: "none"}}\n          >\n            <HelpOutlineIcon',
    },
    {
      why: 'no documentation with support and sales offers',
      find: 'backgroundColor: currentOpenTab === "docs"',
      replace: 'display: "none", backgroundColor: currentOpenTab === "docs"',
    },
  ],
  'components/AdminNavBar.jsx': [
    {
      why: 'no partner settings',
      find: '].filter(Boolean);',
      replace: '].filter((item) => item && item.text !== "Partner");',
    },
  ],
  'components/AppSelection.jsx': [
    { why: 'no public apps', find: '>See More Apps</Link>', replace: '></Link>' },
    { why: 'no public apps', find: '>App Library</span>', replace: '></span>' },
    { why: 'no public apps', find: 'or discover more apps using the`}', replace: '`}' },
  ],
  'components/DashboardOnboarding.jsx': [
    {
      why: 'no production status',
      find: '{!isCloud ? (\n\t\t\t  <div\n',
      replace: '{false ? (\n\t\t\t  <div\n',
    },
  ],
  'components/GlobalSearchDialog.jsx': [
    {
      why: 'no Shuffle Security pages, usecases and documentation',
      find: 'BASE_NAV_ITEMS.filter((n) =>',
      replace: "BASE_NAV_ITEMS.filter((n) => n.platform !== 'security' && !['/usecases', '/docs'].includes(n.path)).filter((n) =>",
      count: 2,
    },
    {
      why: 'no Shuffle Security incidents',
      find: 'corrDebounceRef.current = setTimeout(() => searchCorrelations(query), 300);',
      replace: '',
    },
    { why: 'placeholder', find: 'docs, incidents, or jump', replace: 'or jump' },
  ],
  'components/Billing.jsx': [
    { why: 'only statistics: title', find: 'Billing & Licensing', replace: 'Statistics' },
    {
      why: 'only statistics: no licence text',
      find: '{userdata?.org_status?.includes("integration_partner") && userdata?.org_status?.includes("sub_org") ? null : \n\t\t\t<>',
      replace: '{true ? null : \n\t\t\t<>',
    },
    {
      why: 'only statistics: no production status',
      find: '{!isChildOrg && !isCloud && (!hasActiveLicensedSubscription',
      replace: '{false && (!hasActiveLicensedSubscription',
    },
    {
      why: 'only statistics: no subscriptions',
      find: 'const hasActiveLicensedSubscription =\n\t\tactiveSubscription?.active &&',
      replace: 'const hasActiveLicensedSubscription =\n\t\tfalse &&',
    },
    {
      why: 'only statistics: no run limit',
      find: '{!isCloud &&  (\n\t\t\t\t<div style={{ maxWidth: 800,',
      replace: '{false &&  (\n\t\t\t\t<div style={{ maxWidth: 800,',
    },
    {
      why: 'only statistics: no licensing system tab',
      find: '{(isCloud && !isChildOrg) || selectedOrganization?.cloud_sync ?',
      replace: '{false ?',
    },
  ],
  'components/OrganizationTab.jsx': [
    {
      why: 'tab name',
      find: "\"Notifications\", 'Billing & Stats'];",
      replace: "\"Notifications\", 'Stats'];",
    },
    {
      why: 'tab address',
      find: "decodedTabName === 'billingstats' || decodedTabName === 'billing'",
      replace:
        "decodedTabName === 'billingstats' || decodedTabName === 'billing' || decodedTabName === 'stats'",
    },
    {
      why: 'tab content',
      find: "case 'billing' :",
      replace: "case 'billing' :\n            case 'stats' :",
    },
  ],
  'views/Apps2.jsx': [
    {
      why: 'no public apps',
      find: 'label="Discover Public Apps"\n                style={{',
      replace: 'label="Discover Public Apps"\n                style={{ display: "none",',
    },
  ],
  'views/AngularWorkflow.jsx': [
    {
      why: 'no public apps below the own apps',
      find: '{visibleApps.length <= 2 ?',
      replace: '{true ? null : visibleApps.length <= 2 ?',
    },
    {
      why: 'no public apps if a search finds nothing',
      find: "Couldn't find the apps you were looking for? Searching unactivated apps. Click one of these apps to Activate it for your organisation.",
      replace: 'No apps found.',
    },
    { why: 'no public apps in searches', find: '<CustomAppHits />', replace: '{null}', count: 2 },
    {
      why: 'no Shuffle Security badge',
      find: '{workflow?.background_processing === true ? (',
      replace: '{false ? (',
    },
  ],
  'views/LoginPage.jsx': [
    {
      why: 'no "Self Host" offers',
      find: '{isMobile || embedded ? null : (\n\t\t\t\t\t<>\n\t\t\t\t\t\t<div className={classes.divider}>',
      replace: '{true ? null : (\n\t\t\t\t\t<>\n\t\t\t\t\t\t<div className={classes.divider}>',
    },
    {
      why: 'centre the login box, it is alone now',
      find: 'display: "flex",\n\t\t// flexDirection: "column",',
      replace: 'display: "flex", justifyContent: "center", margin: "0 auto",',
    },
    {
      why: 'keep the width of the login form without the advertising text',
      find: 'width: isMobile ? "100%" : "360px", width: "max-content",',
      replace: 'width: isMobile ? "100%" : "360px",',
    },
    {
      why: 'no advertising text',
      find: '"Find new ways to automate by discovering usecases Shufflers"',
      replace: '""',
    },
  ],
  'views/Welcome.jsx': [
    {
      why: 'no Shuffle Security card',
      find: 'welcomeCardsOptions.map((card) =>',
      replace: 'welcomeCardsOptions.filter((card) => card.title !== "Shuffle Security").map((card) =>',
    },
  ],
  'views/Workflows2.jsx': [
    {
      why: 'no community workflows',
      find: 'label="Community Workflows"\n                                    style={{',
      replace: 'label="Community Workflows"\n                                    style={{ display: "none",',
    },
    {
      why: 'no switch to the community workflows',
      find: 'setCurrTab(2)\n',
      replace: '\n',
    },
    {
      why: 'no hint at the community workflows',
      find: 'No workflows found in this org. Feel free to look into our public workflows!',
      replace: 'No workflows found in this org.',
    },
    {
      why: 'no Shuffle Security badge',
      find: '{data?.background_processing === true ? (',
      replace: '{false ? (',
    },
    {
      why: 'no Shuffle Security tab',
      find: '{backgroundWorkflows.length > 0 &&',
      replace: '{false &&',
    },
  ],
}
