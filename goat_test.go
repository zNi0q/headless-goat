package main

const home = `<!doctype html><html><head>
<title>Acme | Home</title>
<meta name="description" content="Acme builds rockets">
<meta property="og:title" content="Acme">
<link rel="stylesheet" href="/style.css"><script src="/app.js"></script>
</head><body>
<nav class="main nav"><a href="/about">About</a> <a href="/missing">Old page</a>
<a href="https://example.com/">Elsewhere</a> <a href="#top">Top</a></nav>
<img src="/logo.png">
<form id="login" method="post" action="/login">
  <input name="email" type="email"><input name="password" type="password">
  <input name="remember" type="checkbox">
  <select name="plan"><option value="free">Free</option><option value="pro">Pro</option></select>
  <button type="submit" name="go" value="1">Sign in</button>
</form>
<form id="search" action="/search"><input name="q"><input type="submit" value="Search"></form>
<button id="js-only">Menu</button>
<script>document.write("hidden script text")</script>
</body></html>`