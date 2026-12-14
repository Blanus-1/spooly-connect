// Der Namensraum, unter dem Connect dieses Bündel ausliefert, aus der eigenen
// Adresse gelesen. Ein Dialog wird aus dem Platz des Moduls herausgesetzt und
// bekommt die Klassen des Moduls nur, wenn er diesen Namen als data-module trägt.
const treffer = /\/modules\/([^/]+)\/ui\//u.exec(import.meta.url);

export const OWN_MODULE = treffer?.[1] ? decodeURIComponent(treffer[1]) : '';
